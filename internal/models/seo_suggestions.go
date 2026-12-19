package models

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// Saran internal link untuk panel SEO checker di editor artikel
// (kartu #43). Relevansi dihitung dari kategori sama (3 poin),
// tag sama (2 poin per tag), dan kemiripan full-text judul/frasa
// kunci artikel yang sedang diedit (dijepit maks 3, pola yang sama
// dengan RelatedPosts). Hanya artikel tampil publik (bukan draft,
// terjadwal belum waktunya, halaman, atau artikel itu sendiri)
// dan hanya yang benar-benar berkait (skor > 0) yang disarankan —
// tidak ada pengisi artikel terbaru seperti RelatedPosts, supaya
// saran internal link selalu relevan.

// InternalLinkSuggestion satu saran tautan internal + alasan relevansi.
type InternalLinkSuggestion struct {
	Post   Post
	Score  float64
	Reason string // mis. "kategori sama, 2 tag sama, mirip judul/frasa kunci"
}

// InternalLinkSuggestions mengembalikan maks limit saran (default 6,
// maks 10) untuk artikel excludeID (0 = artikel baru) dengan
// kategori/tag pilihan editor saat ini dan query judul+frasa kunci.
func (s *Store) InternalLinkSuggestions(ctx context.Context, excludeID, categoryID int64,
	tagIDs []int64, query string, limit int) ([]InternalLinkSuggestion, error) {
	return s.InternalLinkSuggestionsLang(ctx, excludeID, categoryID, tagIDs, query, limit, "id")
}

// InternalLinkSuggestionsLang saran hanya artikel bahasa yang sama.
func (s *Store) InternalLinkSuggestionsLang(ctx context.Context, excludeID, categoryID int64,
	tagIDs []int64, query string, limit int, lang string) ([]InternalLinkSuggestion, error) {
	lang = NormalizeLanguage(lang)
	if limit <= 0 {
		limit = 6
	}
	if limit > 10 {
		limit = 10
	}
	// Tag unik positif saja.
	seen := map[int64]bool{}
	var tags []int64
	for _, id := range tagIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			tags = append(tags, id)
		}
	}
	long, _ := searchTokens(query)
	titleQuery := strings.Join(long, " ")
	if categoryID <= 0 && len(tags) == 0 && titleQuery == "" {
		return nil, nil // belum ada bahan relevansi sama sekali
	}
	if s.DB == nil {
		return dummySuggestions(excludeID, long, limit, lang), nil
	}

	catExpr := `(CASE WHEN ? > 0 AND p.category_id = ? THEN 1 ELSE 0 END)`
	catArgs := []any{categoryID, categoryID}
	tagExpr := `0`
	var tagArgs []any
	if len(tags) > 0 {
		placeholders := make([]string, len(tags))
		for i, id := range tags {
			placeholders[i] = "?"
			tagArgs = append(tagArgs, id)
		}
		tagExpr = `(SELECT COUNT(*) FROM post_tags pt WHERE pt.post_id = p.id
			AND pt.tag_id IN (` + strings.Join(placeholders, ",") + `))`
	}
	ftExpr := `0`
	var ftArgs []any
	if titleQuery != "" {
		ftExpr = `LEAST(COALESCE(MATCH(p.title, p.excerpt, p.content)
			AGAINST (? IN NATURAL LANGUAGE MODE), 0), 3)`
		ftArgs = append(ftArgs, titleQuery)
	}
	scoreExpr := `(3 * ` + catExpr + ` + 2 * ` + tagExpr + ` + ` + ftExpr + `)`
	scoreArgs := append(append(append([]any{}, catArgs...), tagArgs...), ftArgs...)

	now := s.now()
	// Skor diulang di WHERE (alias SELECT tidak bisa dipakai di
	// WHERE MariaDB) supaya hanya yang berkait (skor > 0) kembali.
	queryArgs := append(append([]any{}, scoreArgs...), catArgs...)
	queryArgs = append(queryArgs, tagArgs...)
	queryArgs = append(queryArgs, excludeID, lang, now, now)
	queryArgs = append(queryArgs, scoreArgs...)
	queryArgs = append(queryArgs, limit)
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+postColumns+", "+scoreExpr+" AS seo_score, "+catExpr+" AS cat_match, "+
			tagExpr+" AS tag_match "+postJoins+
			" WHERE p.type='post' AND p.id<>? AND p.language=? AND "+visibleWhere+
			" AND "+scoreExpr+" > 0"+
			" ORDER BY seo_score DESC, p.published_at DESC, p.id DESC LIMIT ?",
		queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InternalLinkSuggestion
	for rows.Next() {
		var score float64
		var catMatch, tagMatch int
		p, err := scanPost(rows, &score, &catMatch, &tagMatch)
		if err != nil {
			return nil, err
		}
		out = append(out, InternalLinkSuggestion{
			Post: p, Score: score, Reason: suggestionReason(catMatch > 0, tagMatch, score, catMatch, tagMatch),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// suggestionReason menyusun alasan relevansi yang dibaca editor.
// Komponen full-text disimpulkan dari sisa skor setelah kategori/tag.
func suggestionReason(catSame bool, tagCount int, score float64, catMatch, tagMatch int) string {
	var parts []string
	if catSame {
		parts = append(parts, "kategori sama")
	}
	if tagCount > 0 {
		parts = append(parts, strconv.Itoa(tagCount)+" tag sama")
	}
	if score-float64(3*catMatch)-float64(2*tagMatch) > 0.01 {
		parts = append(parts, "mirip judul/frasa kunci")
	}
	if len(parts) == 0 {
		return "relevan"
	}
	return strings.Join(parts, ", ")
}

// dummySuggestions mode tanpa database (demo/test): token judul/
// frasa kunci yang muncul di judul/excerpt artikel terbit dummy.
func dummySuggestions(excludeID int64, tokens []string, limit int, lang string) []InternalLinkSuggestion {
	var out []InternalLinkSuggestion
	for _, p := range PublishedPostsLang(lang) {
		if excludeID > 0 && p.ID == excludeID {
			continue
		}
		hay := strings.ToLower(p.Title + " " + p.Excerpt + " " + p.CategoryName)
		score := 0.0
		for _, tok := range tokens {
			if strings.Contains(hay, tok) {
				score++
			}
		}
		if score > 0 {
			out = append(out, InternalLinkSuggestion{
				Post: p, Score: score, Reason: "mirip judul/frasa kunci",
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Post.PublishedAt.After(out[j].Post.PublishedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
