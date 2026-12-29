package skills

import (
	"strings"
	"testing"
)

func TestEachSkillHasFrontMatter(t *testing.T) {
	for _, name := range []string{"planus-plan", "planus-review"} {
		text, err := Files.ReadFile(name + "/SKILL.md")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		head, _, closed := strings.Cut(strings.TrimPrefix(string(text), "---\n"), "\n---\n")
		if !closed || !strings.HasPrefix(head, "name: "+name+"\ndescription: ") {
			t.Errorf("%s: front matter = %q", name, head)
		}
	}
}
