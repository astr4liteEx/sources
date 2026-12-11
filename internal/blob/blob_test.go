package blob

import (
	"os"
	"testing"
)

func TestDigestPathAndGet(t *testing.T) {
	digest, ref := Digest([]byte("payload"))
	if len(digest) != 64 || ref != "sha256/"+digest {
		t.Fatalf("Digest = %q, %q", digest, ref)
	}
	if !ValidRef(ref) {
		t.Fatalf("ValidRef(%q) = false", ref)
	}
	for _, bad := range []string{"", "sha256/", "sha256/ABC", "md5/" + digest, "sha256/" + digest + "0"} {
		if ValidRef(bad) {
			t.Errorf("ValidRef(%q) = true", bad)
		}
	}
	root := t.TempDir()
	writer := Writer{Root: root}
	gotDigest, gotRef, err := writer.Put([]byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	if gotDigest != digest || gotRef != ref {
		t.Fatalf("Put = %q, %q", gotDigest, gotRef)
	}
	if _, again, err := writer.Put([]byte("payload")); err != nil || again != ref {
		t.Fatalf("idempotent Put = %q, %v", again, err)
	}
	data, err := Get(root, ref)
	if err != nil || string(data) != "payload" {
		t.Fatalf("Get = %q, %v", data, err)
	}
	path, err := Path(root, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("PAYLOAD"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Get(root, ref); err == nil {
		t.Fatal("corrupt blob passed verification")
	}
	if _, _, err := writer.Put([]byte("payload")); err == nil {
		t.Fatal("Put accepted a same-size corrupt blob")
	}
}
