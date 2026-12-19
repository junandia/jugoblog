package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

type AnalyticsRow struct {
	Day     string
	Path    string
	Views   int64
	Uniques int64
}
type ABTest struct {
	ID                                int64
	PostID                            int64
	PostTitle, PostSlug               string
	Name, TitleA, TitleB              string
	ImageA, ImageB, Status            string
	ImpressionsA, ImpressionsB        int64
	ClicksA, ClicksB                  int64
	CreatedAt                         time.Time
}

func VisitorHash(ip, ua, salt string) string {
	sum := sha256.Sum256([]byte(salt + "|" + ip + "|" + ua))
	return hex.EncodeToString(sum[:])
}

// ABVariant pembagian deterministik 50/50 tanpa cookie.
func ABVariant(testID int64, visitorHash string) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(testID, 10) + "|" + visitorHash))
	if sum[0]%2 == 0 {
		return "a"
	}
	return "b"
}

func (s *Store) RecordPageView(ctx context.Context, path, visitorHash string) {
	if s.DB == nil {
		return
	}
	day := time.Now().In(Jakarta).Format("2006-01-02")
	res, _ := s.DB.ExecContext(ctx, `INSERT IGNORE INTO analytics_visitors(day,path,visitor_hash) VALUES(?,?,?)`, day, path, visitorHash)
	uniq := int64(0)
	if res != nil {
		uniq, _ = res.RowsAffected()
	}
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO analytics_daily(day,path,views,uniques) VALUES(?,?,1,?)
		ON DUPLICATE KEY UPDATE views=views+1, uniques=uniques+VALUES(uniques)`, day, path, uniq)
}

func (s *Store) AnalyticsSummary(ctx context.Context, days int) (views, uniques int64, top []AnalyticsRow, daily []AnalyticsRow) {
	if s.DB == nil {
		return
	}
	_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(views),0),COALESCE(SUM(uniques),0) FROM analytics_daily WHERE day>=DATE_SUB(CURDATE(),INTERVAL ? DAY)`, days).Scan(&views, &uniques)
	rows, err := s.DB.QueryContext(ctx, `SELECT path,SUM(views),SUM(uniques) FROM analytics_daily
		WHERE day>=DATE_SUB(CURDATE(),INTERVAL ? DAY) GROUP BY path ORDER BY SUM(views) DESC LIMIT 20`, days)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r AnalyticsRow
			if rows.Scan(&r.Path, &r.Views, &r.Uniques) == nil {
				top = append(top, r)
			}
		}
	}
	rows2, err := s.DB.QueryContext(ctx, `SELECT day,SUM(views),SUM(uniques) FROM analytics_daily
		WHERE day>=DATE_SUB(CURDATE(),INTERVAL ? DAY) GROUP BY day ORDER BY day DESC LIMIT 31`, days)
	if err == nil {
		defer rows2.Close()
		for rows2.Next() {
			var r AnalyticsRow
			if rows2.Scan(&r.Day, &r.Views, &r.Uniques) == nil {
				daily = append(daily, r)
			}
		}
	}
	return
}

func (s *Store) CreateABTest(ctx context.Context, t ABTest) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO ab_tests(post_id,name,title_a,title_b,image_a,image_b) VALUES(?,?,?,?,?,?)`,
		t.PostID, t.Name, t.TitleA, t.TitleB, t.ImageA, t.ImageB)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
func (s *Store) ListABTests(ctx context.Context) ([]ABTest, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,t.post_id,p.title,p.slug,t.name,t.title_a,t.title_b,t.image_a,t.image_b,t.status,t.created_at,
		(SELECT COUNT(*) FROM ab_events e WHERE e.test_id=t.id AND e.variant='a' AND e.event='impression'),
		(SELECT COUNT(*) FROM ab_events e WHERE e.test_id=t.id AND e.variant='b' AND e.event='impression'),
		(SELECT COUNT(*) FROM ab_events e WHERE e.test_id=t.id AND e.variant='a' AND e.event='click'),
		(SELECT COUNT(*) FROM ab_events e WHERE e.test_id=t.id AND e.variant='b' AND e.event='click')
		FROM ab_tests t JOIN posts p ON p.id=t.post_id ORDER BY t.created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ABTest
	for rows.Next() {
		var t ABTest
		if err := rows.Scan(&t.ID, &t.PostID, &t.PostTitle, &t.PostSlug, &t.Name, &t.TitleA, &t.TitleB, &t.ImageA, &t.ImageB, &t.Status, &t.CreatedAt, &t.ImpressionsA, &t.ImpressionsB, &t.ClicksA, &t.ClicksB); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (s *Store) RunningABTest(ctx context.Context, postID int64) (ABTest, bool) {
	if s.DB == nil {
		return ABTest{}, false
	}
	var t ABTest
	err := s.DB.QueryRowContext(ctx, `SELECT id,post_id,name,title_a,title_b,image_a,image_b,status FROM ab_tests WHERE post_id=? AND status='running' ORDER BY id DESC LIMIT 1`, postID).
		Scan(&t.ID, &t.PostID, &t.Name, &t.TitleA, &t.TitleB, &t.ImageA, &t.ImageB, &t.Status)
	return t, err == nil
}
func (s *Store) RecordABEvent(ctx context.Context, testID int64, variant, event, visitorHash string) {
	if s.DB == nil {
		return
	}
	day := time.Now().In(Jakarta).Format("2006-01-02")
	_, _ = s.DB.ExecContext(ctx, `INSERT IGNORE INTO ab_events(test_id,variant,event,visitor_hash,day) VALUES(?,?,?,?,?)`, testID, variant, event, visitorHash, day)
}
func (s *Store) FinishABTest(ctx context.Context, id int64, winner string) error {
	var t ABTest
	if err := s.DB.QueryRowContext(ctx, `SELECT post_id,title_a,title_b,image_a,image_b FROM ab_tests WHERE id=?`, id).
		Scan(&t.PostID, &t.TitleA, &t.TitleB, &t.ImageA, &t.ImageB); err != nil {
		return err
	}
	status := "stopped"
	if winner == "a" || winner == "b" {
		status = "winner_" + winner
		title, image := t.TitleA, t.ImageA
		if winner == "b" {
			title, image = t.TitleB, t.ImageB
		}
		if image != "" {
			// Thumbnail pemenang disimpan sebagai URL di meta og bila bukan media id;
			// judul diterapkan langsung. Featured image URL eksternal tidak dipaksakan.
			_, _ = s.DB.ExecContext(ctx, `UPDATE posts SET title=? WHERE id=?`, title, t.PostID)
		} else {
			_, _ = s.DB.ExecContext(ctx, `UPDATE posts SET title=? WHERE id=?`, title, t.PostID)
		}
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE ab_tests SET status=? WHERE id=?`, status, id)
	return err
}
