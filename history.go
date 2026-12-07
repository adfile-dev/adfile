package adfile

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNoHistory is the error of opening the history of a project
	// that keeps none.
	ErrNoHistory = errors.New("adfile: the project keeps no revisions")

	// ErrNoRevision is the error of an id that is of no revision.
	ErrNoRevision = errors.New("adfile: no such revision")

	// ErrNoRevisionFile is the error of a file a revision does not
	// have.
	ErrNoRevisionFile = errors.New("adfile: the revision has no such file")

	// ErrRevisionUnchanged is the error of saving files that are as the
	// latest revision has them.
	ErrRevisionUnchanged = errors.New("adfile: the files are as the latest revision has them")
)

// Revision is the files of a project as they were saved at a time.
type Revision struct {
	// ID names the revision, and says nothing else: it is whatever the
	// place the revisions are kept in knows one by.
	ID string `json:"id"`

	Time time.Time `json:"time"`

	// Author is the name of who saved it, and Message what they said of
	// it.
	Author  string `json:"author,omitempty"`
	Message string `json:"message,omitempty"`

	// Files are the files of the project the revision changed, by name.
	Files []string `json:"files"`
}

// RevisionsRequest says which revisions are asked for.
type RevisionsRequest struct {
	// Name is a file whose revisions are asked for. It is optional.
	//
	// Zero means those of any file of the project.
	Name string

	// Limit is the most revisions to return.
	Limit int
}

// ReadRevisionRequest names a file as a revision has it.
type ReadRevisionRequest struct {
	Revision string
	Name     string
}

// SaveRevisionRequest says what a new revision is of.
type SaveRevisionRequest struct {
	// Message is what is said of the revision.
	Message string

	// Also are files beside the project's own that the revision is to
	// have as they are now, by name: what the project's files name, as
	// an image. It is optional.
	//
	// Zero means the project's files alone.
	Also []string
}

// History is the past of a project's files: the revisions they were
// saved as, and what a file said at one. A file is named by its path in
// the project, with slashes. The files of now are not in it: they may
// say what no revision does yet, and Unsaved says which do. It says
// nothing of where the revisions are kept.
type History interface {
	// Revisions returns the revisions that changed a file of the
	// project, the latest first.
	Revisions(ctx context.Context, req RevisionsRequest) ([]Revision, error)

	// Read returns a file as a revision has it. The error is
	// [ErrNoRevision] or [ErrNoRevisionFile] where there is none.
	Read(ctx context.Context, req ReadRevisionRequest) ([]byte, error)

	// Unsaved returns the files of the project that are not as the
	// latest revision has them: changed, new or gone.
	Unsaved(ctx context.Context) ([]string, error)

	// CanSave reports why a revision cannot be saved now, nil where one
	// can: it is asked before what the revision is to record is done.
	CanSave(ctx context.Context, req SaveRevisionRequest) error

	// Save saves the files of the project as they are now as a new
	// revision, and nothing else of where they are kept. The error is
	// [ErrRevisionUnchanged] where none of them differs from the latest
	// one.
	Save(ctx context.Context, req SaveRevisionRequest) (Revision, error)
}
