package git

import (
	"log/slog"
	"time"
)

//go:generate gtrace

// Trace is a set of runtime hooks a [History] calls as it works. A hook
// that returns a func is called when a thing starts, and the func when
// it is done. Each is optional.
//
// Zero means nobody is told.
//
//gtrace:gen
type Trace struct {
	// OnRevisions is called when revisions are listed, of one file
	// where name is not empty, and the func with how many there are.
	OnRevisions func(name string, limit int) func(revisions int, err error)

	// OnRead is called when a file is read as a revision has it, and
	// the func with the size of what was read.
	OnRead func(revision, name string) func(size int, err error)

	// OnUnsaved is called when the files that differ from the latest
	// revision are asked for, and the func with them.
	OnUnsaved func() func(files []string, err error)

	// OnCanSave is called when it is asked whether a revision can be
	// saved, and the func with why it cannot.
	OnCanSave func() func(err error)

	// OnSave is called when a revision is saved, and the func with its
	// id and the files it changed.
	OnSave func() func(revision string, files []string, err error)

	// OnIdentity is called when the name a revision is saved in is
	// looked for, for a repository that has its .git directory at
	// gitDir and the branch checked out, and the func with the author
	// and the committer that were found, each a name and an email.
	OnIdentity func(gitDir, branch string) func(author, committer string, err error)

	// OnConfigFile is called when a file of git's configuration was
	// looked for, with whether it is there and so was read.
	OnConfigFile func(file string, found bool)

	// OnConfigInclude is called when a file of git's configuration
	// names another to include, with the condition it has, which is
	// empty where it has none, and whether the file is included.
	OnConfigInclude func(file, condition string, included bool)
}

// LoggerTrace returns a [Trace] that logs every hook to a logger, at the
// debug level.
func LoggerTrace(logger *slog.Logger) Trace {
	// done logs the end of a thing that started at start.
	done := func(logger *slog.Logger, start time.Time, msg, failed string, err error, attrs ...any) {
		logger = logger.With(slog.Duration("latency", time.Since(start)))
		if err != nil {
			logger.Debug(failed, slog.String("error", err.Error()))
			return
		}
		logger.Debug(msg, attrs...)
	}
	return Trace{
		OnRevisions: func(name string, limit int) func(int, error) {
			start := time.Now()
			logger := logger.With(
				slog.String("name", name),
				slog.Int("limit", limit),
			)
			return func(revisions int, err error) {
				done(logger, start, "git revisions listed", "git revisions not listed", err,
					slog.Int("revisions", revisions),
				)
			}
		},
		OnRead: func(revision, name string) func(int, error) {
			start := time.Now()
			logger := logger.With(
				slog.String("revision", revision),
				slog.String("name", name),
			)
			return func(size int, err error) {
				done(logger, start, "git revision read", "git revision not read", err,
					slog.Int("size", size),
				)
			}
		},
		OnUnsaved: func() func([]string, error) {
			start := time.Now()
			return func(files []string, err error) {
				done(logger, start, "git unsaved files listed", "git unsaved files not listed", err,
					slog.Any("files", files),
				)
			}
		},
		OnCanSave: func() func(error) {
			start := time.Now()
			return func(err error) {
				done(logger, start, "git revision can be saved", "git revision cannot be saved", err)
			}
		},
		OnSave: func() func(string, []string, error) {
			start := time.Now()
			return func(revision string, files []string, err error) {
				done(logger, start, "git revision saved", "git revision not saved", err,
					slog.String("revision", revision),
					slog.Any("files", files),
				)
			}
		},
		OnIdentity: func(gitDir, branch string) func(string, string, error) {
			start := time.Now()
			logger := logger.With(
				slog.String("gitdir", gitDir),
				slog.String("branch", branch),
			)
			return func(author, committer string, err error) {
				done(logger, start, "git identity found", "git identity not found", err,
					slog.String("author", author),
					slog.String("committer", committer),
				)
			}
		},
		OnConfigFile: func(file string, found bool) {
			logger.Debug("git configuration file",
				slog.String("file", file),
				slog.Bool("found", found),
			)
		},
		OnConfigInclude: func(file, condition string, included bool) {
			logger.Debug("git configuration include",
				slog.String("file", file),
				slog.String("condition", condition),
				slog.Bool("included", included),
			)
		},
	}
}
