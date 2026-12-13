package model

type Action string

const (
	AddID   Action = "add"
	Rematch Action = "rematch"
	Artwork Action = "artwork"
)

type Decision struct {
	Action          Action
	Item            Item
	Field, Old, New string
	Reason          Reason
	Match           Match
	Children        []Item
}

type Plan struct {
	Record     Record
	Library    Library
	Path       string
	Primary    Decision
	Enrichment []Decision
}

type Readback struct {
	Item     Item
	Children []Item
	Err      error
}
