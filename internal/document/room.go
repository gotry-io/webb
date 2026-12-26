package document

// A room is the memory of one instance of PDFium, reserved at the size it may grow to: it
// never moves, and the system fills it as far as it is used
// (docs/design/documents.md, The memory of a PDF).
type room struct {
	space []byte
	short bool // whether PDFium asked for more than there is
}

func newRoom(size int) (*room, error) {
	space, err := reserve(size)
	if err != nil {
		return nil, err
	}
	return &room{space: space}, nil
}

// Reallocate is the room's beginning, as much of it as PDFium asks for.
func (r *room) Reallocate(size uint64) []byte {
	if size > uint64(len(r.space)) {
		r.short = true
		return nil
	}
	return r.space[:size]
}

// Free leaves the room as it is: the runtime calls it when an instance is told to end,
// while PDFium may still be on its way there. release is for when it has ended.
func (r *room) Free() {}

func (r *room) release() { giveBack(r.space) }
