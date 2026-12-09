package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func setupIsolatedConfigEnv(t *testing.T) (xdgDir, workDir string) {
	t.Helper()
	base := t.TempDir()
	xdgDir = filepath.Join(base, "xdg")
	workDir = filepath.Join(base, "work")
	if err := os.MkdirAll(xdgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("FP_LINE_WIDTH", "")
	t.Setenv("FP_SENTENCE_SPACES", "")
	t.Setenv("FP_TAB_STOP", "")
	t.Setenv("FP_AESTHETIC_WRAP", "")
	t.Chdir(workDir)
	return xdgDir, workDir
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseConfigSentenceSpacesFallback(t *testing.T) {
	tests := []struct {
		name         string
		userIni      string
		projectIni   string
		env          string
		args         []string
		wantSpaces   int
		wantFallback int
	}{
		{
			name:         "default with -s0",
			args:         []string{"-s0"},
			wantSpaces:   0,
			wantFallback: 2,
		},
		{
			name:         "default with -s=0",
			args:         []string{"-s=0"},
			wantSpaces:   0,
			wantFallback: 2,
		},
		{
			name:         "default with -s 0",
			args:         []string{"-s", "0"},
			wantSpaces:   0,
			wantFallback: 2,
		},
		{
			name:         "user ini sets 0 falls back to built-in default",
			userIni:      "sentence_spaces = 0\n",
			wantSpaces:   0,
			wantFallback: 2,
		},
		{
			name:         "user ini nonzero then -s0",
			userIni:      "sentence_spaces = 1\n",
			args:         []string{"-s0"},
			wantSpaces:   0,
			wantFallback: 1,
		},
		{
			name:         "user ini nonzero then project ini 0",
			userIni:      "sentence_spaces = 1\n",
			projectIni:   "sentence_spaces = 0\n",
			wantSpaces:   0,
			wantFallback: 1,
		},
		{
			name:         "project ini overrides user ini as fallback",
			userIni:      "sentence_spaces = 1\n",
			projectIni:   "sentence_spaces = 3\n",
			args:         []string{"-s0"},
			wantSpaces:   0,
			wantFallback: 3,
		},
		{
			name:         "invalid project ini does not affect fallback",
			userIni:      "sentence_spaces = 1\n",
			projectIni:   "sentence_spaces = 4\nnot valid ini\n",
			args:         []string{"-s0"},
			wantSpaces:   0,
			wantFallback: 1,
		},
		{
			name:         "env 0 falls back to project ini",
			userIni:      "sentence_spaces = 1\n",
			projectIni:   "sentence_spaces = 3\n",
			env:          "0",
			wantSpaces:   0,
			wantFallback: 3,
		},
		{
			name:         "env nonzero overrides project ini 0 as fallback for -s0",
			userIni:      "sentence_spaces = 1\n",
			projectIni:   "sentence_spaces = 0\n",
			env:          "4",
			args:         []string{"-s0"},
			wantSpaces:   0,
			wantFallback: 4,
		},
		{
			name:         "project ini nonzero overrides user ini 0",
			userIni:      "sentence_spaces = 0\n",
			projectIni:   "sentence_spaces = 1\n",
			wantSpaces:   1,
			wantFallback: 1,
		},
		{
			name:         "cli nonzero overrides env 0",
			env:          "0",
			args:         []string{"-s3"},
			wantSpaces:   3,
			wantFallback: 3,
		},
		{
			name:         "cli -s1 -s0 uses 1 as fallback",
			args:         []string{"-s1", "-s0"},
			wantSpaces:   0,
			wantFallback: 1,
		},
		{
			name:         "cli -s0 -s3 disables autodetect",
			args:         []string{"-s0", "-s3"},
			wantSpaces:   3,
			wantFallback: 3,
		},
		{
			name:         "negative value does not replace fallback",
			userIni:      "sentence_spaces = 3\n",
			env:          "-1",
			args:         []string{"-s0"},
			wantSpaces:   0,
			wantFallback: 3,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			xdgDir, workDir := setupIsolatedConfigEnv(t)
			if tc.userIni != "" {
				writeTestFile(t, filepath.Join(xdgDir, "fp", "fp.ini"), tc.userIni)
			}
			if tc.projectIni != "" {
				writeTestFile(t, filepath.Join(workDir, ".fp.ini"), tc.projectIni)
			}
			if tc.env != "" {
				t.Setenv("FP_SENTENCE_SPACES", tc.env)
			}

			cfg := parseConfig(tc.args)
			if cfg.sentenceSpaces != tc.wantSpaces || cfg.sentenceSpacesFallback != tc.wantFallback {
				t.Fatalf("parseConfig(%v) = (spaces=%d, fallback=%d), want (spaces=%d, fallback=%d)",
					tc.args, cfg.sentenceSpaces, cfg.sentenceSpacesFallback, tc.wantSpaces, tc.wantFallback)
			}
		})
	}
}

func TestCountSentenceSpaces(t *testing.T) {
	tests := []struct {
		name string
		text string
		want map[int]int
	}{
		{
			name: "empty",
			text: "",
			want: map[int]int{},
		},
		{
			name: "trailing spaces ignored",
			text: "Hello world.   ",
			want: map[int]int{},
		},
		{
			name: "tabs and nbsp ignored",
			text: "First.\tSecond. \tThird.\u00a0Fourth.  Fifth.",
			want: map[int]int{2: 1},
		},
		{
			name: "closing quotes and parens",
			text: `He said "Hi."  (Really?)  She whispered “Yes.”   Done!`,
			want: map[int]int{2: 2, 3: 1},
		},
		{
			name: "abbreviations ignored",
			text: "Dr. Smith (e.g. here) met Prof. Jones (approx.) at noon.  End.",
			want: map[int]int{2: 1},
		},
		{
			name: "large space count supported",
			text: "First.     Second.",
			want: map[int]int{5: 1},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := make(map[int]int)
			countSentenceSpaces(tc.text, got)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("countSentenceSpaces(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestResolveSentenceSpaces(t *testing.T) {
	tests := []struct {
		name     string
		counts   map[int]int
		fallback int
		want     int
	}{
		{
			name:     "empty uses fallback",
			counts:   map[int]int{},
			fallback: 1,
			want:     1,
		},
		{
			name:     "unique winner",
			counts:   map[int]int{1: 3, 2: 2, 3: 2},
			fallback: 2,
			want:     1,
		},
		{
			name:     "tie with fallback among leaders",
			counts:   map[int]int{1: 2, 2: 2},
			fallback: 1,
			want:     1,
		},
		{
			name:     "tie with fallback outside leaders",
			counts:   map[int]int{1: 2, 3: 2},
			fallback: 2,
			want:     2,
		},
		{
			name:     "three-way tie uses fallback",
			counts:   map[int]int{1: 1, 2: 1, 3: 1},
			fallback: 4,
			want:     4,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveSentenceSpaces(tc.counts, tc.fallback)
			if got != tc.want {
				t.Fatalf("resolveSentenceSpaces(%v, %d) = %d, want %d",
					tc.counts, tc.fallback, got, tc.want)
			}
		})
	}
}

func TestProcessAutodetectWithConfigFallbacks(t *testing.T) {
	t.Run("undetectable input falls back to project ini", func(t *testing.T) {
		xdgDir, workDir := setupIsolatedConfigEnv(t)
		writeTestFile(t, filepath.Join(xdgDir, "fp", "fp.ini"), "sentence_spaces = 3\n")
		writeTestFile(t, filepath.Join(workDir, ".fp.ini"), "sentence_spaces = 1\n")
		t.Setenv("FP_SENTENCE_SPACES", "0")

		cfg := parseConfig(nil)
		lines := []string{
			"First sentence ends at newline.",
			"Second sentence also ends at newline.",
		}
		got := process(lines, cfg)
		want := []string{"First sentence ends at newline. Second sentence also ends at newline."}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("tie falls back to env over project ini", func(t *testing.T) {
		_, workDir := setupIsolatedConfigEnv(t)
		writeTestFile(t, filepath.Join(workDir, ".fp.ini"), "sentence_spaces = 1\n")
		t.Setenv("FP_SENTENCE_SPACES", "3")

		cfg := parseConfig([]string{"-s0"})
		lines := []string{"One. Two.  Three."}
		got := process(lines, cfg)
		want := []string{"One.   Two.   Three."}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("aesthetic wrap with autodetected single spacing", func(t *testing.T) {
		setupIsolatedConfigEnv(t)
		cfg := parseConfig([]string{"-s0", "-a", "-w30"})
		lines := []string{
			"Alpha beta. Gamma delta.",
			"Epsilon zeta. Eta theta.",
		}
		got := process(lines, cfg)
		want := []string{
			"Alpha beta. Gamma delta.",
			"Epsilon zeta. Eta theta.",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestWordEndsSentenceAbbreviations(t *testing.T) {
	nonBreaking := []string{
		"Mr.", "Dr.", "Rev.", "Sen.", "Rep.", "Gov.", "Pres.", "Hon.",
		"Gen.", "Col.", "Lt.", "Sgt.", "Capt.", "Maj.", "Adm.", "Cmdr.",
		"St.", "Mt.", "Ft.",
		"vs.", "Vs.", "approx.", "Approx.", "e.g.", "E.g.", "i.e.", "I.e.",
		"viz.", "Viz.", "cf.", "Cf.", "ca.", "esp.", "incl.", "excl.",
		"fig.", "Fig.", "vol.", "Vol.", "pp.", "Ch.", "chap.", "Chap.",
		"Sec.", "sect.", "Sect.", "eq.", "Eq.", "para.", "Para.",
		"est.", "Est.", "ver.", "Ver.",
		"(cf.", "(E.g.", `(est.)`,
	}
	for _, w := range nonBreaking {
		if wordEndsSentence(w) {
			t.Errorf("wordEndsSentence(%q) = true, want false", w)
		}
	}

	breaking := []string{
		"rev.", "rep.", "ft.", "sec.", "ch.",
		"No.", "no.", "etc.", "Jr.", "p.", "v.", "Oct.", "al.",
	}
	for _, w := range breaking {
		if !wordEndsSentence(w) {
			t.Errorf("wordEndsSentence(%q) = false, want true", w)
		}
	}
}
