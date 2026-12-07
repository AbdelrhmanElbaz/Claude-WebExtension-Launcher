package main

import (
	"testing"

	"claude-webext-patcher/extensions"
)

func TestBundledExtensionsAreEmbedded(t *testing.T) {
	extensions.BundledFS = EmbeddedFS
	if err := extensions.CheckBundled(); err != nil {
		t.Fatal(err)
	}
}
