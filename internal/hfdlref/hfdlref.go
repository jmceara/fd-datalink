// Package hfdlref reads the output of a reference HFDL decoder run as an external program, for the tests that
// compare decoders on real recordings: the text output with raw frames (a header line in brackets, a hex dump of
// the unit, then the decoded text) and the JSON output of the same run, one object per line in the same order.
// Nothing of the reference decoder is used but its output files, which are never committed.
package hfdlref

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Entry is one unit the reference decoder printed: its raw octets and its JSON object (the value of "hfdl").
type Entry struct {
	Raw  []byte
	JSON map[string]any
}

// Kind is "spdu", "mpdu" or "lpdu", from the JSON object.
func (e Entry) Kind() string {
	for _, k := range []string{"spdu", "mpdu", "lpdu"} {
		if _, ok := e.JSON[k]; ok {
			return k
		}
	}
	return ""
}

// Get walks the JSON object along keys (map keys or decimal array indexes) and returns what it finds, nil when the
// path does not exist.
func (e Entry) Get(path ...string) any {
	var v any = e.JSON
	for _, k := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[k]
		case []any:
			var i int
			if _, err := fmt.Sscan(k, &i); err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

// Num returns Get as a number (0 when absent).
func (e Entry) Num(path ...string) float64 {
	f, _ := e.Get(path...).(float64)
	return f
}

// Str returns Get as a string ("" when absent).
func (e Entry) Str(path ...string) string {
	s, _ := e.Get(path...).(string)
	return s
}

// Bool returns Get as a boolean.
func (e Entry) Bool(path ...string) bool {
	b, _ := e.Get(path...).(bool)
	return b
}

// Load reads every pair name.raw.txt + name.raw.json of dir and returns the entries of each, keyed by name.
func Load(dir string) (map[string][]Entry, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.raw.txt"))
	if err != nil {
		return nil, err
	}
	out := map[string][]Entry{}
	for _, txt := range names {
		base := strings.TrimSuffix(txt, ".raw.txt")
		raws, err := readText(txt)
		if err != nil {
			return nil, err
		}
		objs, err := readJSON(base + ".raw.json")
		if err != nil {
			return nil, err
		}
		if len(raws) != len(objs) {
			return nil, fmt.Errorf("%s: %d text entries, %d JSON", filepath.Base(base), len(raws), len(objs))
		}
		es := make([]Entry, len(raws))
		for i := range raws {
			es[i] = Entry{Raw: raws[i], JSON: objs[i]}
		}
		out[filepath.Base(base)] = es
	}
	return out, nil
}

func readText(name string) ([][]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out [][]byte
	in := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if strings.HasPrefix(l, "[") {
			out = append(out, nil)
			in = true
			continue
		}
		if !in {
			continue
		}
		h := l
		if i := strings.IndexByte(h, '|'); i >= 0 {
			h = h[:i]
		}
		b, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(h), " ", ""))
		if err != nil || len(b) == 0 || !strings.HasPrefix(l, " ") {
			in = false
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], b...)
	}
	return out, sc.Err()
}

func readJSON(name string) ([]map[string]any, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" {
			continue
		}
		var v struct {
			HFDL map[string]any `json:"hfdl"`
		}
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
		}
		out = append(out, v.HFDL)
	}
	return out, sc.Err()
}
