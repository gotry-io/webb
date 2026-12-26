package compare

// Memory is what comparing has learned about a page: which of its lines come and go,
// and since when it says something that is not told yet. It is bounded, and what it holds
// are digests, of use to this package only.
type Memory struct {
	Seen    map[uint64]int64 `json:"seen,omitzero"`    // when each was last found to come and go
	Waiting map[uint64]int64 `json:"waiting,omitzero"` // since when each has been there
	Keys    map[uint64]int64 `json:"keys,omitzero"`    // of entries, when each was last listed
}
