package picture

import (
	"bytes"
	"testing"
)

func TestARowStaysWhileOneOtherBandIsOpen(t *testing.T) {
	const width = 16
	p, err := Read(written(width, 3*band, func(y int) []byte {
		return bytes.Repeat([]byte{byte(y / band * 50)}, width*depth)
	}))
	if err != nil {
		t.Fatal(err)
	}
	p.row(0)
	p.row(band)
	row := p.row(0)
	was := bytes.Clone(row)
	p.row(2 * band)
	if !bytes.Equal(row, was) {
		t.Errorf("the row shows %v after one of another band was asked for, want %v", row[:depth], was[:depth])
	}
}
