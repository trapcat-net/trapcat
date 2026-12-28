package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tk "modernc.org/tk9.0"
)

// widths are the widths of the columns that the admin changed, by table.
type widths map[string][]int

// widthsPath is where the widths are kept, or "" if there is no such place.
func widthsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "Trapcat", "columns.json")
}

func loadWidths(path string) widths {
	w := widths{}
	if data, err := os.ReadFile(path); err != nil || json.Unmarshal(data, &w) != nil || w == nil { //nolint:gosec // G304: our own file
		return widths{}
	}
	return w
}

// save keeps the widths. If that fails, only the next start is different, so
// it is not worth an error message.
func (w widths) save(path string) {
	data, err := json.Marshal(w)
	if err != nil || path == "" || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o600)
}

// fit returns the kept widths for a table whose own widths are standard. They
// may come from a larger window, and Tk would then squeeze the narrow columns
// away, so they are scaled down to the usual sum.
func (w widths) fit(name string, standard []int) []int {
	kept := w[name]
	if len(kept) != len(standard) {
		return standard // from another build
	}
	usual, sum := 0, 0
	for i := range kept {
		if kept[i] < 1 || kept[i] > 10_000 {
			return standard
		}
		usual, sum = usual+standard[i], sum+kept[i]
	}
	out := make([]int, len(kept))
	for i := range kept {
		if out[i] = kept[i]; sum > usual {
			out[i] = max(20, kept[i]*usual/sum)
		}
	}
	return out
}

func (t *table) widths() []int {
	out := make([]int, len(t.columns))
	for i := range out {
		options := strings.Fields(t.tree.Column(i)) // -width 110 -minwidth 20 ...
		if at := slices.Index(options, "-width"); at >= 0 && at+1 < len(options) {
			out[i], _ = strconv.Atoi(options[at+1])
		}
	}
	return out
}

func (t *table) setWidths(w []int) {
	for i := range w {
		t.tree.Column(i, tk.Width(w[i]))
	}
}

func (t *table) standard() []int {
	out := make([]int, len(t.columns))
	for i, c := range t.columns {
		out[i] = c.width
	}
	return out
}
