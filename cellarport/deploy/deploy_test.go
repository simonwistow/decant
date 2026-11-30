// Package deploy holds cellarport's deployment configuration. Its only Go
// code is this test, which guards what container builds may see.
package deploy

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The image build context is the repository root, and Fly's remote builder
// uploads all of it that .dockerignore leaves in. Personal exports and
// deploy credentials must never be in it.
func TestDockerignoreExcludesPrivateDirs(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", ".dockerignore"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ignored := map[string]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		if line := strings.TrimSpace(s.Text()); line != "" && !strings.HasPrefix(line, "#") {
			ignored[strings.Trim(line, "/")] = true
		}
	}
	for _, dir := range []string{"data", "secrets", "cellarport/secrets", ".git"} {
		if !ignored[dir] {
			t.Errorf(".dockerignore does not exclude %s/", dir)
		}
	}
}
