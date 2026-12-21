package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAngelXProjectKey(t *testing.T) {
	// Native 0.2.10 fixtures, including punctuation and a truncated slug.
	for path, want := range map[string]string{
		"/tmp/tmp5vlwiee6/.a__-b@!~09_-.":                               "tmp-tmp5vlwiee6--a---b---09-acdbcdec9d7a7ccd",
		"/tmp/tmpeu45ockx/Test-.foo_ +ç  ok/" + strings.Repeat("x", 95): "tmp-tmpeu45ockx-Test--foo------ok-xxxxxxxxxxxxxxxxxxxxxxxxxx-74c590438170fd85",
	} {
		if got := angelXProjectKey(path); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestAngelXNativeSession(t *testing.T) {
	setEmptyHomes(t, t.TempDir())
	p := angelXProvider{}
	cwd := t.TempDir()
	id := "1797853738616-1111093-0"
	path := filepath.Join(p.sessions(), id+".json")
	workspace, _ := json.Marshal(cwd)
	writeFile(t, path, `{"schema":"angel-project-session/v1","workspace":`+string(workspace)+`,"history":[
 {"role":"System","content":"not a turn"},{"role":"Harness","content":"not a prompt"},
 {"role":"User","content":"selam api_key=example"},{"role":"Assistant","content":"","tool_calls":[{}]},
 {"role":"Tool","content":"private"},{"role":"Assistant","content":"yanıt\n  code"},
 {"role":"User","content":"devam"}]}`)
	writeFile(t, filepath.Join(p.sessions(), "empty.json"), `{"schema":"angel-project-session/v1","workspace":`+string(workspace)+`,"history":[]}`)
	writeFile(t, filepath.Join(p.sessions(), "bad.json"), `{`)
	rows := DiscoverFiltered(ProviderAngelX, cwd, "devam")
	if len(rows) != 1 || len(p.Discover()) != 1 {
		t.Fatalf("rows: %#v", rows)
	}
	row, ok := LookupExact(id)
	if !ok || row.Provider != ProviderAngelX || row.File != path || row.FirstUser != "selam api_key=[redacted]" || row.LastUser != "devam" {
		t.Fatalf("row: %#v", row)
	}
	if got := row.ResumeCommand(ResumeOptions{Dangerous: true}); !reflect.DeepEqual(got, []string{"angelX", "--yolo", "--workspace", cwd, "--resume", id}) {
		t.Fatal(got)
	}
	want := []Turn{{"user", "selam api_key=example"}, {"assistant", "yanıt\n  code"}, {"user", "devam"}}
	for _, target := range []Provider{ProviderAngelX, ProviderCodex} {
		copy, err := Convert(row, target, HandoffOptions{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := Transcript(copy)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v %v", target, got, err)
		}
		if target == ProviderAngelX {
			if err := Delete(copy); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(copy.File); !os.IsNotExist(err) {
				t.Fatal("copy still exists")
			}
		}
	}
	other := row
	other.File = filepath.Join(t.TempDir(), id+".json")
	if Delete(other) == nil {
		t.Fatal("accepted foreign path")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
