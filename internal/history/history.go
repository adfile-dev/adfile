// Package history is the past of a project's files: the revisions they
// were saved as, and what a file said at one. Where the revisions are
// kept is a package below this one, one for each way.
package history

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNone is the error of opening the history of a project that
	// keeps none.
	ErrNone = errors.New("history: the project keeps no revisions")

	// ErrNoRevision is the error of an id that is of no revision.
	ErrNoRevision = errors.New("history: no such revision")

	// ErrNoFile is the error of a file a revision does not have.
	ErrNoFile = errors.New("history: the revision has no such file")

	// ErrUnchanged is the error of saving files that are as the latest
	// revision has them.
	ErrUnchanged = errors.New("history: the files are as the latest revision has them")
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

// ReadRequest names a file as a revision has it.
type ReadRequest struct {
	Revision string
	Name     string
}

// SaveRequest says what a new revision is of.
type SaveRequest struct {
	// Message is what is said of the revision.
	Message string

	// Also are files beside the project's own that the revision is to
	// have as they are now, by name: what the project's files name, as
	// an image. It is optional.
	//
	// Zero means the project's files alone.
	Also []string
}

// History is the revisions of a project's files. A file is named by its
// path in the project, with slashes. The files of now are not in it: they
// may say what no revision does yet, and Unsaved says which do.
type History interface {
	// Revisions returns the revisions that changed a file of the
	// project, the latest first.
	Revisions(ctx context.Context, req RevisionsRequest) ([]Revision, error)

	// Read returns a file as a revision has it. The error is
	// [ErrNoRevision] or [ErrNoFile] where there is none.
	Read(ctx context.Context, req ReadRequest) ([]byte, error)

	// Unsaved returns the files of the project that are not as the
	// latest revision has them: changed, new or gone.
	Unsaved(ctx context.Context) ([]string, error)

	// CanSave reports why a revision cannot be saved now, nil where one
	// can: it is asked before what the revision is to record is done.
	CanSave(ctx context.Context, req SaveRequest) error

	// Save saves the files of the project as they are now as a new
	// revision, and nothing else of where they are kept. The error is
	// [ErrUnchanged] where none of them differs from the latest one.
	Save(ctx context.Context, req SaveRequest) (Revision, error)
}
