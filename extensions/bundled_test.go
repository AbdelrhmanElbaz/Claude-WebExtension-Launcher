package extensions

import (
	"testing"
	"testing/fstest"
)

func TestBundledHashAndName(t *testing.T) {
	old := BundledFS
	defer func() { BundledFS = old }()

	b := bundledExtension{Folder: "x", Source: "src/x"}
	BundledFS = fstest.MapFS{
		"src/x/manifest.json": {Data: []byte(`{"name":"Thing","version":"1"}`)},
		"src/x/sub/a.js":      {Data: []byte("a")},
	}
	h1, err := bundledHash(b)
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := bundledHash(b)
	if h1 != h2 {
		t.Fatal("hash isn't stable")
	}
	if name, err := bundledName(b); err != nil || name != "Thing" {
		t.Fatalf("name = %q, %v", name, err)
	}

	BundledFS = fstest.MapFS{
		"src/x/manifest.json": {Data: []byte(`{"name":"Thing","version":"1"}`)},
		"src/x/sub/a.js":      {Data: []byte("b")},
	}
	if h3, _ := bundledHash(b); h3 == h1 {
		t.Fatal("hash didn't change with the content")
	}
}
