package explore

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"trie/internal/extract"
	"trie/internal/fetch"
)

// TestLiveFigures takes the figures the page EXPLORE_LIVE_FIGURES draws with its own elements, as a read of it would,
// into EXPLORE_LIVE_OUT (figure-1.jpg on, and figures.json):
//
//	EXPLORE_LIVE=1 EXPLORE_LIVE_FIGURES=<page> EXPLORE_LIVE_OUT=<dir> go test -count=1 -run TestLiveFigures ./internal/explore
func TestLiveFigures(t *testing.T) {
	live(t)
	page, out := os.Getenv("EXPLORE_LIVE_FIGURES"), os.Getenv("EXPLORE_LIVE_OUT")
	if page == "" || out == "" {
		t.Skip("EXPLORE_LIVE_FIGURES or EXPLORE_LIVE_OUT is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	scope, err := fetch.PublisherScope(page)
	if err != nil {
		t.Fatal(err)
	}
	res, err := fetch.New(16).Fetch(ctx, page, scope, 2_000_000)
	if err != nil {
		t.Fatal(err)
	}
	ex := extract.ExtractPage(string(res.Body), res.URL, true)
	var figures []extract.Figure
	at := ""
	for _, src := range ex.Images {
		if on, f, ok := extract.FigureOf(src); ok {
			figures, at = append(figures, f), on
		}
	}
	if len(figures) == 0 {
		t.Fatalf("no figure the page draws: %d pictures", len(ex.Images))
	}
	start := time.Now()
	shots := NewShots(out).Figures(ctx, at, figures, time.Now().Add(time.Minute))
	type taken struct {
		File          string `json:"file,omitempty"`
		Bytes         int    `json:"bytes"`
		Width, Height int    // CSS pixels
		Pixels        [2]int `json:"pixels"`
	}
	report := struct {
		Seconds float64 `json:"seconds"`
		Figures []taken `json:"figures"`
	}{}
	for i, shot := range shots {
		r := taken{Bytes: len(shot.JPEG), Width: shot.Width, Height: shot.Height}
		if len(shot.JPEG) > 0 {
			r.File = "figure-" + strconv.Itoa(i+1) + ".jpg"
			if err := os.WriteFile(filepath.Join(out, r.File), shot.JPEG, 0o644); err != nil {
				t.Fatal(err)
			}
			if cfg, err := jpeg.DecodeConfig(bytes.NewReader(shot.JPEG)); err == nil {
				r.Pixels = [2]int{cfg.Width, cfg.Height}
			}
		}
		report.Figures = append(report.Figures, r)
	}
	report.Seconds = time.Since(start).Seconds()
	data, _ := json.MarshalIndent(report, "", " ")
	t.Logf("%s", data)
	if err := os.WriteFile(filepath.Join(out, "figures.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	for i, r := range report.Figures {
		if r.Bytes == 0 {
			t.Errorf("figure %d not taken", i+1)
		}
	}
}
