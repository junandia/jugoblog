package models

import (
	"context"
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Pencarian full-text + artikel terkait (migration 0006: indeks
// FULLTEXT ft_posts_search pada posts(title, excerpt, content)).
//
// Batas MariaDB yang ditangani di sini: token < 3 huruf
// (innodb_ft_min_token_size default) dan stopword tidak terindeks,
// jadi kata pendek dicari dengan LIKE substring dan frasa utuh
// selalu ikut sebagai jalur LIKE cadangan. Mode NATURAL LANGUAGE
// berarti operator boolean (+, -, *, ", dll) di query user tidak
// punya arti khusus, jadi tidak perlu sanitasi operator; query
// tetap dikirim sebagai parameter terikat.

// SearchResult hasil satu halaman pencarian.
type SearchResult struct {
	Posts      []Post
	Total      int
	Page       int // halaman efektif (dijepit ke rentang valid)
	PerPage    int
	TotalPages int
}

// searchTokens memecah query jadi token alfanumerik unik huruf kecil.
// Token panjang (>=3 rune) layak full-text; token pendek jalur LIKE.
func searchTokens(q string) (long, short []string) {
	seen := map[string]bool{}
	for _, tok := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if tok == "" || seen[tok] {
			continue
		}
		seen[tok] = true
		if utf8.RuneCountInString(tok) >= 3 {
			long = append(long, tok)
		} else {
			short = append(short, tok)
		}
	}
	return long, short
}

func likeArg(s string) string {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
	return "%" + esc + "%"
}

// searchWhere membangun syarat + argumen pencarian (tanpa syarat
// tampil publik) dan ekspresi relevansi untuk ORDER BY.
//
//   - Ada token panjang: MATCH ... AGAINST natural language > 0,
//     digabung (AND) syarat LIKE tiap token pendek bila ada, ATAU
//     frasa utuh ketemu sebagai substring (menangkap stopword dan
//     kata yang hanya muncul sebagai bagian kata lain).
//   - Hanya token pendek: tiap token wajib ketemu substring (AND).
//   - Query tanpa token alfanumerik (mis. "!!!"): substring frasa.
func searchWhere(q string) (where string, args []any, relevance string, relArgs []any) {
	long, short := searchTokens(q)
	phrase := `(p.title LIKE ? OR p.excerpt LIKE ? OR p.content LIKE ?)`
	phraseArgs := []any{likeArg(q), likeArg(q), likeArg(q)}
	shortCond := func() (string, []any) {
		var parts []string
		var a []any
		for _, tok := range short {
			parts = append(parts, phrase)
			a = append(a, likeArg(tok), likeArg(tok), likeArg(tok))
		}
		return strings.Join(parts, " AND "), a
	}
	switch {
	case len(long) > 0:
		ft := strings.Join(long, " ")
		match := `MATCH(p.title, p.excerpt, p.content) AGAINST (? IN NATURAL LANGUAGE MODE)`
		cond := match + " > 0"
		args = append(args, ft)
		if len(short) > 0 {
			sc, sa := shortCond()
			cond = "(" + cond + " AND " + sc + ")"
			args = append(args, sa...)
		}
		where = "(" + cond + " OR " + phrase + ")"
		args = append(args, phraseArgs...)
		return where, args, match, []any{ft}
	case len(short) > 0:
		sc, sa := shortCond()
		return "(" + sc + ")", sa, "", nil
	default:
		return phrase, phraseArgs, "", nil
	}
}

// SearchPostsPage pencarian artikel tampil publik terpaginasi,
// urut relevansi full-text lalu terbaru. Tiap hasil membawa Snippet
// HTML aman (teks ter-escape + <mark>) di sekitar kata yang cocok.
func (s *Store) SearchPostsPage(ctx context.Context, q string, page, perPage int) (SearchResult, error) {
	return s.SearchPostsPageLang(ctx, q, page, perPage, "id")
}

// SearchPostsPageLang pencarian hanya artikel satu bahasa.
func (s *Store) SearchPostsPageLang(ctx context.Context, q string, page, perPage int, lang string) (SearchResult, error) {
	lang = NormalizeLanguage(lang)
	q = strings.TrimSpace(q)
	if perPage <= 0 {
		perPage = 10
	}
	if page < 1 {
		page = 1
	}
	res := SearchResult{Page: page, PerPage: perPage}
	if q == "" {
		return res, nil
	}
	if s.DB == nil {
		var matched []Post
		long, short := searchTokens(q)
		tokens := append(append([]string{}, long...), short...)
		for _, p := range PublishedPostsLang(lang) {
			hay := strings.ToLower(p.Title + " " + p.Excerpt + " " +
				strings.Join(p.Content, " ") + " " + p.CategoryName)
			ok := strings.Contains(hay, strings.ToLower(q))
			if !ok && len(tokens) > 0 {
				ok = true
				for _, tok := range tokens {
					if !strings.Contains(hay, tok) {
						ok = false
						break
					}
				}
			}
			if ok {
				p.Snippet = SearchSnippet(p, q)
				matched = append(matched, p)
			}
		}
		res.Total = len(matched)
		res.TotalPages = totalPages(res.Total, perPage)
		res.Page = clampPage(page, res.TotalPages)
		start := (res.Page - 1) * perPage
		if start < len(matched) {
			end := start + perPage
			if end > len(matched) {
				end = len(matched)
			}
			res.Posts = matched[start:end]
		}
		return res, nil
	}
	where, args, relevance, relArgs := searchWhere(q)
	now := s.now()
	base := "p.type='post' AND p.language=? AND " + where + " AND " + visibleWhere
	baseArgs := append(append([]any{lang}, args...), now, now)
	if err := s.DB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM posts p WHERE "+base, baseArgs...).Scan(&res.Total); err != nil {
		return res, err
	}
	res.TotalPages = totalPages(res.Total, perPage)
	res.Page = clampPage(page, res.TotalPages)
	if res.Total == 0 {
		return res, nil
	}
	queryArgs := append(append([]any{}, baseArgs...), relArgs...)
	queryArgs = append(queryArgs, perPage, (res.Page-1)*perPage)
	// Relevansi kosong (jalur LIKE murni): urut terbaru saja.
	// (ORDER BY 0 tidak valid di MariaDB.)
	order := " ORDER BY p.published_at DESC, p.id DESC"
	if relevance != "" {
		order = " ORDER BY " + relevance + " DESC, p.published_at DESC, p.id DESC"
	}
	posts, err := s.queryPosts(ctx, base+order+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return res, err
	}
	for i := range posts {
		posts[i].Snippet = SearchSnippet(posts[i], q)
	}
	res.Posts = posts
	return res, nil
}

func totalPages(total, perPage int) int {
	if total <= 0 {
		return 0
	}
	return (total + perPage - 1) / perPage
}

func clampPage(page, pages int) int {
	if page < 1 {
		return 1
	}
	if pages > 0 && page > pages {
		return pages
	}
	return page
}

// SearchPosts kompatibilitas lama: halaman pertama sebanyak limit.
func (s *Store) SearchPosts(ctx context.Context, q string, limit int) ([]Post, error) {
	res, err := s.SearchPostsPage(ctx, q, 1, limit)
	return res.Posts, err
}

var htmlTagRe = regexp.MustCompile(`(?s)<[^>]*>`)

// plainText membuang tag HTML, mengurai entitas, dan merapikan spasi.
func plainText(s string) string {
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

// SearchSnippet potongan teks bersih di sekitar kecocokan pertama
// dengan kata cocok dibungkus <mark>. Aman XSS: teks asli di-escape
// per segmen dan hanya tag <mark> buatan fungsi ini yang disisipkan,
// jadi markup dari konten/query tidak pernah lolos mentah.
func SearchSnippet(p Post, q string) string {
	long, short := searchTokens(q)
	tokens := append(append([]string{}, long...), short...)
	// Token terpanjang dulu supaya highlight tidak memotong kata lain.
	sort.Slice(tokens, func(i, j int) bool { return len(tokens[i]) > len(tokens[j]) })

	sources := []string{plainText(p.ContentHTML), plainText(p.Excerpt),
		plainText(strings.Join(p.Content, " "))}
	text := ""
	for _, src := range sources {
		if src == "" {
			continue
		}
		if text == "" {
			text = src
		}
		lower := strings.ToLower(src)
		for _, tok := range tokens {
			if strings.Contains(lower, tok) {
				text = src
				goto found
			}
		}
	}
found:
	if text == "" {
		return ""
	}
	runes := []rune(text)
	lowerRunes := []rune(strings.ToLower(text))
	// Posisi kecocokan pertama (indeks rune).
	pos := -1
	for _, tok := range tokens {
		if i := runeIndex(lowerRunes, []rune(tok)); i >= 0 && (pos < 0 || i < pos) {
			pos = i
		}
	}
	start, end := 0, len(runes)
	const window = 200
	if len(runes) > window {
		if pos > 60 {
			start = pos - 60
		}
		end = start + window
		if end > len(runes) {
			end = len(runes)
			start = end - window
		}
		// Rapikan ke batas kata.
		for start > 0 && runes[start-1] != ' ' {
			start++
		}
		for end < len(runes) && runes[end] != ' ' {
			end--
		}
	}
	segment := runes[start:end]
	lowerSeg := lowerRunes[start:end]
	var b strings.Builder
	if start > 0 {
		b.WriteString("… ")
	}
	for i := 0; i < len(segment); {
		matched := 0
		for _, tok := range tokens {
			tr := []rune(tok)
			if i+len(tr) <= len(lowerSeg) && string(lowerSeg[i:i+len(tr)]) == tok {
				matched = len(tr)
				break
			}
		}
		if matched > 0 {
			b.WriteString("<mark>")
			b.WriteString(html.EscapeString(string(segment[i : i+matched])))
			b.WriteString("</mark>")
			i += matched
		} else {
			b.WriteString(html.EscapeString(string(segment[i : i+1])))
			i++
		}
	}
	if end < len(runes) {
		b.WriteString(" …")
	}
	return b.String()
}

func runeIndex(hay, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(hay) {
		return -1
	}
	for i := 0; i+len(needle) <= len(hay); i++ {
		if string(hay[i:i+len(needle)]) == string(needle) {
			return i
		}
	}
	return -1
}

// RelatedPosts artikel terkait maks limit (default 4): satu query
// dengan skor = kategori sama 3 + tag sama 2 per tag + kemiripan
// full-text judul artikel ini (dijepit maks 3 supaya tidak menenggelamkan
// kategori/tag). Hanya post tampil publik, bukan diri sendiri/draft/page.
// Urut skor desc lalu terbaru; bila yang berkait (skor>0) kurang dari
// limit, sisa diisi artikel terbaru lain (skor 0) agar layout tetap
// hidup — label "Artikel Terkait" di template apa adanya, urutan tetap
// menaruh yang benar-benar berkait di depan.
func (s *Store) RelatedPosts(ctx context.Context, post Post, limit int) ([]Post, error) {
	if limit <= 0 {
		limit = 4
	}
	if s.DB == nil {
		var same, other []Post
		for _, p := range PublishedPostsLang(post.Lang()) {
			if p.ID == post.ID {
				continue
			}
			if post.CategorySlug != "" && p.CategorySlug == post.CategorySlug {
				same = append(same, p)
			} else {
				other = append(other, p)
			}
		}
		out := append(same, other...)
		if len(out) > limit {
			out = out[:limit]
		}
		return out, nil
	}
	now := s.now()
	// Judul sebagai query full-text: token >=3 saja; kosong berarti
	// komponen judul 0 (MATCH dengan query kosong tetap valid tapi
	// kita hindari supaya skor bersih).
	long, _ := searchTokens(post.Title)
	titleQuery := strings.Join(long, " ")
	score := `(CASE WHEN ? > 0 AND p.category_id = ? THEN 3 ELSE 0 END)
		+ 2 * (SELECT COUNT(*) FROM post_tags pt
			WHERE pt.post_id = p.id
			  AND pt.tag_id IN (SELECT tag_id FROM post_tags WHERE post_id = ?))`
	scoreArgs := []any{post.CategoryID, post.CategoryID, post.ID}
	if titleQuery != "" {
		score += ` + LEAST(COALESCE(MATCH(p.title, p.excerpt, p.content)
			AGAINST (? IN NATURAL LANGUAGE MODE), 0), 3)`
		scoreArgs = append(scoreArgs, titleQuery)
	}
	queryArgs := append(scoreArgs, post.ID, post.Lang(), now, now, limit)
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+postColumns+", "+score+" AS related_score "+postJoins+
			" WHERE p.type='post' AND p.id<>? AND p.language=? AND "+visibleWhere+
			" ORDER BY related_score DESC, p.published_at DESC, p.id DESC LIMIT ?",
		queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []Post
	for rows.Next() {
		var scoreVal float64
		p, err := scanPost(rows, &scoreVal)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadTags(ctx, posts); err != nil {
		return nil, err
	}
	return posts, nil
}
