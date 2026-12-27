package vault

import (
	"strings"
	"testing"
)

func TestSplitOffer(t *testing.T) {
	file := "dc-20261228T121212.123456789Z-0123456789abcdef.vol"
	hash := strings.Repeat("0", 64)
	o := offer{ID: id(), Job: id(), File: file, Parts: []part{{file + ".001",hash,1},{file,hash,200}}}
	if !o.valid() {
		t.Fatal("valid split offer rejected")
	}
	for _, name := range []string{"../a.001",file+".002", "objects/"+hash+".dcchunk",file} {
		o.Parts[0].Path = name
		if o.valid() {
			t.Fatal("invalid path accepted", name)
		}
	}
}
