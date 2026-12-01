package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func sumOf(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func TestShellQuote_PathWithQuoteAndSpace_IsSafelyQuoted(t *testing.T) {
	if got := shellQuote("it's a file"); got != `'it'\''s a file'` {
		t.Errorf("shellQuote = %s", got)
	}
}

func TestParseSHA256_ValidAndInvalidOutput(t *testing.T) {
	digest := sumOf("x")
	if got, err := parseSHA256(digest + "  file\n"); err != nil || got != digest {
		t.Errorf("parseSHA256 = %q, %v", got, err)
	}
	if _, err := parseSHA256("sha256sum: nope: No such file\n"); err == nil {
		t.Error("garbage output must be an error")
	}
}

func TestVerifyPaths_MatchingTree_ReportsOK(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"a.txt": "alpha", "sub/b.txt": "beta"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report, err := verifyPaths(context.Background(), root, "/srv/data", func(remote string) (string, error) {
		return sumOf(files[remote[len("/srv/data/"):]]), nil
	})
	if err != nil {
		t.Fatalf("verifyPaths: %v", err)
	}
	if !report.OK() || report.Files != 2 || report.Bytes != int64(len("alpha")+len("beta")) {
		t.Fatalf("report = %+v, want 2 matching files", report)
	}
}

func TestVerifyPaths_CorruptedRemoteFile_IsReported(t *testing.T) {
	local := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(local, []byte("good"), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := verifyPaths(context.Background(), local, "/srv/f.bin", func(string) (string, error) {
		return sumOf("bad"), nil
	})
	if err != nil {
		t.Fatalf("verifyPaths: %v", err)
	}
	if report.OK() || len(report.Mismatched) != 1 || report.Mismatched[0] != "/srv/f.bin" {
		t.Fatalf("report = %+v, want one mismatch", report)
	}
}

func TestVerifyPaths_RemoteHashUnavailable_ReturnsThatError(t *testing.T) {
	local := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(local, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := verifyPaths(context.Background(), local, "/r", func(string) (string, error) {
		return "", ErrVerifyUnavailable
	})
	if err != ErrVerifyUnavailable {
		t.Fatalf("err = %v, want ErrVerifyUnavailable", err)
	}
}
