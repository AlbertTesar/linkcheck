package report

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"linkcheck/internal/model"
)

func sampleResults() []model.Result {
	return []model.Result{
		{URL: "https://a.test/", Status: model.StatusOK, Code: 200, Duration: 40 * time.Millisecond},
		{URL: "https://a.test/gone", Status: model.StatusBroken, Code: 404, Duration: 12 * time.Millisecond},
		{URL: "https://a.test/slow", Status: model.StatusRedirect, Code: 301,
			Chain: []string{"https://a.test/slow", "https://b.test/new"}, Duration: 90 * time.Millisecond},
		{URL: "https://dead.test/", Status: model.StatusError, Message: "dial tcp: no such host"},
	}
}

func TestCountTalliesStatuses(t *testing.T) {
	s := Count(sampleResults(), 5*time.Second)

	if s.Total != 4 {
		t.Errorf("Total = %d, ожидали 4", s.Total)
	}
	want := map[model.Status]int{
		model.StatusOK:       1,
		model.StatusBroken:   1,
		model.StatusRedirect: 1,
		model.StatusError:    1,
	}
	got := map[model.Status]int{
		model.StatusOK:       s.OK,
		model.StatusBroken:   s.Broken,
		model.StatusRedirect: s.Redirect,
		model.StatusError:    s.Errors,
	}
	for st, n := range want {
		if got[st] != n {
			t.Errorf("%s: посчитано %d, ожидали %d", st, got[st], n)
		}
	}
	if s.SlowestMS < 89 || s.SlowestMS > 91 {
		t.Errorf("SlowestMS = %.2f, ожидали около 90 (самый медленный запрос)", s.SlowestMS)
	}
}

func TestTextPutsProblemsFirst(t *testing.T) {
	s := Count(sampleResults(), time.Second)
	var buf bytes.Buffer
	if err := s.Text(&buf, sampleResults()); err != nil {
		t.Fatalf("Text вернул ошибку: %v", err)
	}
	out := buf.String()

	for _, want := range []string{"https://a.test/gone", "404", "no such host"} {
		if !strings.Contains(out, want) {
			t.Errorf("в отчёте нет %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "https://a.test/") != 1 {
		t.Errorf("стартовая ссылка встречается лишний раз:\n%s", out)
	}
}

func TestTextOnCleanRun(t *testing.T) {
	s := Count([]model.Result{{URL: "https://a.test/", Status: model.StatusOK}}, time.Millisecond)
	var buf bytes.Buffer
	if err := s.Text(&buf, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Битых ссылок нет") {
		t.Errorf("чистый прогон должен радовать, а вышло:\n%s", buf.String())
	}
}

func TestJSONWritesReadableFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")

	s := Count(sampleResults(), 2*time.Second)
	if err := s.JSON(path, sampleResults()); err != nil {
		t.Fatalf("записать отчёт не вышло: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(data), `"duration_ms": 90`) {
		t.Errorf("в файле нет duration_ms в миллисекундах:\n%s", data)
	}

	var payload struct {
		Summary
		Results []model.Result `json:"results"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("файл не парсится: %v\n%s", err, data)
	}
	if len(payload.Results) != 4 || payload.Summary.Broken != 1 {
		t.Errorf("разбор отчёта разошёлся: %+v", payload)
	}
}

func TestLineShowsRedirectChain(t *testing.T) {
	line := Line(model.Result{
		URL:    "https://a.test/slow",
		Status: model.StatusRedirect,
		Depth:  2,
		Chain:  []string{"https://a.test/slow", "https://b.test/new"},
	})
	for _, want := range []string{"r ", "https://a.test/slow", "-> https://b.test/new"} {
		if !strings.Contains(line, want) {
			t.Errorf("в строке %q нет %q", line, want)
		}
	}

	plain := Line(model.Result{URL: "https://a.test/", Status: model.StatusOK, Depth: 0})
	if strings.Contains(plain, "->") {
		t.Errorf("у ok-ссылки не место стрелкам: %q", plain)
	}
}
