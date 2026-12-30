package models

import "testing"

func TestSeriesURLPath(t *testing.T) {
	cases := []struct {
		series Series
		want   string
	}{
		{Series{Slug: "belajar-go", Language: "id"}, "/seri/belajar-go/"},
		{Series{Slug: "learn-go", Language: "en"}, "/en/series/learn-go/"},
		{Series{Slug: "belajar-go"}, "/seri/belajar-go/"},
		{Series{Slug: "belajar-go", Language: "xx"}, "/seri/belajar-go/"},
	}
	for _, c := range cases {
		if got := c.series.URLPath(); got != c.want {
			t.Errorf("Series%+v URLPath=%q mau %q", c.series, got, c.want)
		}
	}
	if got := (Post{Language: "en", SeriesSlug: "learn-go"}).SeriesURLPath(); got != "/en/series/learn-go/" {
		t.Errorf("Post.SeriesURLPath en=%q", got)
	}
	if got := (Post{Language: "id"}).SeriesURLPath(); got != "" {
		t.Errorf("Post tanpa seri SeriesURLPath=%q mau kosong", got)
	}
}
