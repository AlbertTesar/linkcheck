package report

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"linkcheck/internal/model"
)

type Summary struct {
	Total     int           `json:"total"`
	OK        int           `json:"ok"`
	Redirect  int           `json:"redirect"`
	Broken    int           `json:"broken"`
	Errors    int           `json:"errors"`
	Skipped   int           `json:"skipped"`
	Duration  time.Duration `json:"-"`
	SlowestMS float64       `json:"slowest_ms"`
}

func Count(results []model.Result, elapsed time.Duration) Summary {
	s := Summary{Duration: elapsed}
	for _, r := range results {
		if ms := float64(r.Duration.Nanoseconds()) / float64(time.Millisecond); ms > s.SlowestMS {
			s.SlowestMS = ms
		}
		switch r.Status {
		case model.StatusOK:
			s.OK++
		case model.StatusRedirect:
			s.Redirect++
		case model.StatusBroken:
			s.Broken++
		case model.StatusError:
			s.Errors++
		default:
			s.Skipped++
		}
	}
	s.Total = len(results)
	return s
}

// порядок вывода: сначала битые
func (s Summary) Text(w io.Writer, results []model.Result) error {
	bad := make([]model.Result, 0, s.Broken+s.Errors)
	for _, r := range results {
		if r.Status == model.StatusBroken || r.Status == model.StatusError {
			bad = append(bad, r)
		}
	}
	sort.SliceStable(bad, func(i, j int) bool { return bad[i].Status < bad[j].Status })

	fmt.Fprintf(w, "\nПроверено ссылок: %d за %s\n\n", s.Total, s.Duration.Round(time.Millisecond))

	if len(bad) == 0 {
		fmt.Fprintln(w, "Битых ссылок нет.")
	} else {
		fmt.Fprintf(w, "Требуют внимания (%d):\n", len(bad))
		for _, r := range bad {
			note := r.Message
			if note == "" && r.Code != 0 {
				note = fmt.Sprintf("HTTP %d", r.Code)
			}
			fmt.Fprintf(w, "  %-8s %s\n           %s\n", r.Status, r.URL, note)
		}
	}

	fmt.Fprintf(w, "\nВсего: ok=%d redirect=%d broken=%d error=%d skipped=%d\n",
		s.OK, s.Redirect, s.Broken, s.Errors, s.Skipped)
	return nil
}

func (s Summary) JSON(path string, results []model.Result) error {
	payload := struct {
		Summary
		Results []model.Result `json:"results"`
	}{Summary: s, Results: results}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// живой вывод (-v)
func Line(r model.Result) string {
	mark := map[model.Status]string{
		model.StatusOK:       ".",
		model.StatusRedirect: "r",
		model.StatusBroken:   "X",
		model.StatusError:    "?",
		model.StatusSkipped:  "-",
	}[r.Status]

	var b strings.Builder
	fmt.Fprintf(&b, "%s %-7d %s", mark, r.Depth, r.URL)
	if len(r.Chain) > 1 {
		b.WriteString(" -> " + strings.Join(r.Chain[1:], " -> "))
	}
	return b.String()
}
