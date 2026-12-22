package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// writeTestTree creates the named files below root, including subdirectories.
func writeTestTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		target := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVerifyPaths_RootSymlinkToDirectory_HashesTheTargetFiles(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	writeTestTree(t, data, map[string]string{"a.txt": "alpha", "sub/b.txt": "beta"})
	link := filepath.Join(root, "link")
	if err := os.Symlink(data, link); err != nil {
		t.Fatal(err)
	}

	sums := map[string]string{
		"/srv/data/a.txt":     sumOf("alpha"),
		"/srv/data/sub/b.txt": sumOf("beta"),
	}
	report, err := verifyPaths(context.Background(), link, "/srv/data", func(remote string) (string, error) {
		return sums[remote], nil
	})
	if err != nil {
		t.Fatalf("verifyPaths: %v", err)
	}
	if !report.OK() || report.Files != 2 || report.Bytes != int64(len("alpha")+len("beta")) {
		t.Fatalf("report = %+v, want the two files behind the link", report)
	}
}

func TestVerifyPaths_SymlinkedFileInsideTree_IsHashedLikeTheUpload(t *testing.T) {
	root := t.TempDir()
	writeTestTree(t, root, map[string]string{"target.txt": "payload"})
	if err := os.Symlink(filepath.Join(root, "target.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}

	report, err := verifyPaths(context.Background(), root, "/srv/data", func(string) (string, error) {
		return sumOf("payload"), nil
	})
	if err != nil {
		t.Fatalf("verifyPaths: %v", err)
	}
	if !report.OK() || report.Files != 2 || report.Bytes != int64(2*len("payload")) {
		t.Fatalf("report = %+v, want the regular file and the symlinked file", report)
	}
}

func TestVerifyPaths_OnlyUncheckableEntries_ReturnsNothingChecked(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sub, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	_, err := verifyPaths(context.Background(), root, "/srv/data", func(remote string) (string, error) {
		t.Errorf("no remote file should be hashed, got %s", remote)
		return "", nil
	})
	if !errors.Is(err, errVerifyNothingChecked) {
		t.Fatalf("err = %v, want errVerifyNothingChecked", err)
	}
}

func TestParseSHA256_EscapedFileName_ParsesTheDigest(t *testing.T) {
	digest := sumOf("escaped")
	outputs := []string{
		"\\" + digest + "  a\\\\b.txt\n",
		"\\" + digest + `  new\nline.txt` + "\n",
	}
	for _, output := range outputs {
		if got, err := parseSHA256(output); err != nil || got != digest {
			t.Errorf("parseSHA256(%q) = %q, %v; want %q", output, got, err, digest)
		}
	}
	if _, err := parseSHA256("\\sha256sum: nope: No such file\n"); err == nil {
		t.Error("an escaped line without a digest must be an error")
	}
}

func TestVerifyRemoteTree_LocalFolderWithExtraFiles_ReportsOnlyTheRemoteFiles(t *testing.T) {
	remoteRoot := t.TempDir()
	writeTestTree(t, remoteRoot, map[string]string{"data/a.txt": "alpha", "data/sub/b.txt": "beta"})
	client := newTestSFTP(t, remoteRoot)

	local := t.TempDir()
	writeTestTree(t, local, map[string]string{
		"a.txt":     "alpha",
		"sub/b.txt": "beta",
		"notes.txt": "left over from an older download of the same folder",
	})
	sums := map[string]string{
		"data/a.txt":     sumOf("alpha"),
		"data/sub/b.txt": sumOf("beta"),
	}
	report, err := verifyRemoteTree(context.Background(), local, "data", func(remote string) (string, error) {
		sum, ok := sums[remote]
		if !ok {
			return "", errors.New("remote file was never part of the download: " + remote)
		}
		return sum, nil
	}, func(root string, visit func(rel string, size int64) error) error {
		return walkRemoteTree(client, root, visit)
	})
	if err != nil {
		t.Fatalf("verifyRemoteTree: %v", err)
	}
	if !report.OK() || report.Files != 2 || report.Bytes != int64(len("alpha")+len("beta")) {
		t.Fatalf("report = %+v, want only the two downloaded files", report)
	}
}

func TestVerifyRemoteTree_MissingLocalFile_ReturnsError(t *testing.T) {
	remoteRoot := t.TempDir()
	writeTestTree(t, remoteRoot, map[string]string{"data/a.txt": "alpha", "data/b.txt": "beta"})
	client := newTestSFTP(t, remoteRoot)

	local := t.TempDir()
	writeTestTree(t, local, map[string]string{"a.txt": "alpha"})
	_, err := verifyRemoteTree(context.Background(), local, "data", func(string) (string, error) {
		return sumOf("alpha"), nil
	}, func(root string, visit func(rel string, size int64) error) error {
		return walkRemoteTree(client, root, visit)
	})
	if err == nil || !strings.Contains(err.Error(), "b.txt") {
		t.Fatalf("err = %v, want a missing-file error for b.txt", err)
	}
}

func TestVerifyRemoteTree_CorruptedLocalCopy_IsReported(t *testing.T) {
	remoteRoot := t.TempDir()
	writeTestTree(t, remoteRoot, map[string]string{"data/a.txt": "alpha"})
	client := newTestSFTP(t, remoteRoot)

	local := t.TempDir()
	writeTestTree(t, local, map[string]string{"a.txt": "wrong"})
	report, err := verifyRemoteTree(context.Background(), local, "data", func(string) (string, error) {
		return sumOf("alpha"), nil
	}, func(root string, visit func(rel string, size int64) error) error {
		return walkRemoteTree(client, root, visit)
	})
	if err != nil {
		t.Fatalf("verifyRemoteTree: %v", err)
	}
	if report.OK() || len(report.Mismatched) != 1 || report.Mismatched[0] != "data/a.txt" {
		t.Fatalf("report = %+v, want one mismatch for data/a.txt", report)
	}
}
