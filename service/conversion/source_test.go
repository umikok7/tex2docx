package conversion

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEquationNumberingAndAppendix(t *testing.T) {
	p := &project{labels: map[string]string{}}
	s := p.number(`\chapter{Theory}
\begin{equation}x=1\label{eq:first}\end{equation}
\begin{align}
 a &= \begin{cases}1\\2\end{cases}\label{eq:case}\\
 b &= 3\notag\\
 c &= 4\label{eq:last}
\end{align}
\appendix\chapter{Appendix}
\begin{table}\caption{Test}\label{tab:appendix}\end{table}
\begin{equation}z=5\label{eq:appendix}\end{equation}`)
	for key, want := range map[string]string{"eq:first": "1.1", "eq:case": "1.2", "eq:last": "1.3", "tab:appendix": "A.1", "eq:appendix": "A.1"} {
		if got := p.labels[key]; got != want {
			t.Errorf("%s: got %q want %q", key, got, want)
		}
	}
	if !strings.Contains(s, `\text{(1.3)}`) || strings.Contains(s, `\label{eq:last}`) {
		t.Fatal("equation normalization lost numbering")
	}
}
func TestProjectMissingReferencesAndRecursiveIncludes(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "main.tex"), []byte(`\documentclass{article}\begin{document}\bibliography{missing}\end{document}`), 0600)
	if _, e := loadProject(dir, "main.tex"); e == nil || !strings.Contains(e.Error(), "参考文献") {
		t.Fatalf("expected missing bibliography, got %v", e)
	}
	_ = os.WriteFile(filepath.Join(dir, "main.tex"), []byte(`\documentclass{article}\input{main}`), 0600)
	if _, e := loadProject(dir, "main.tex"); e == nil || !strings.Contains(e.Error(), "循环") {
		t.Fatalf("expected cycle error, got %v", e)
	}
}
