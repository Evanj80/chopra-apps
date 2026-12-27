// Package catalog resolves synthetic Plex file evidence to a single manager file.
// It never accesses the filesystem or calls a manager.
package catalog

import (
	"errors"
	"path"
	"slices"
	"strings"
)

var (
	ErrScope     = errors.New("library or service is outside the configured scope")
	ErrPath      = errors.New("path is missing, unsafe, or outside its configured root")
	ErrIdentity  = errors.New("stable media identity is missing or conflicting")
	ErrUnmatched = errors.New("no matching manager file")
	ErrAmbiguous = errors.New("multiple or conflicting manager files")
	ErrEvidence  = errors.New("file size, episode scope, or link evidence is unsafe")
)

// Mapping is selected by trusted server configuration, never by browser input.
type Mapping struct {
	Library, Service, PlexRoot, ManagerRoot string
	Allowed                                 bool
}

// IDs contains stable external IDs keyed by namespace, such as tmdb or tvdb.
type File struct {
	Library, Service, Path, Kind string
	RecordID, FileID             int64
	ExternalIDs                  map[string]string
	Size                         int64
	// Episodes contains stable episode IDs for every episode sharing this file.
	Episodes []string
	// LinkCount and SafeOtherLinks must come from trusted file evidence.
	LinkCount      int
	SafeOtherLinks bool
	// Identity is optional evidence, such as a verified device and inode pair.
	Identity string
}

type Match struct {
	RecordID, FileID int64
	RelativePath     string
	Hardlinked       bool
}

// relative accepts absolute POSIX paths only and rejects traversal even when
// cleaning would place the result back within the root.
func relative(root, file string) (string, bool) {
	for _, p := range []string{root, file} {
		if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
			return "", false
		}
		for _, part := range strings.Split(p, "/") {
			if part == "." || part == ".." {
				return "", false
			}
		}
	}
	root, file = path.Clean(root), path.Clean(file)
	if root == "/" || file == root || !strings.HasPrefix(file, root+"/") {
		return "", false
	}
	return strings.TrimPrefix(file, root+"/"), true
}

func sameIDs(a, b map[string]string) bool {
	matched := false
	for _, key := range []string{"tmdb", "tvdb", "imdb"} {
		x, y := a[key], b[key]
		if x == "" || y == "" {
			continue
		}
		if x != y {
			return false
		}
		matched = true
	}
	return matched
}

func sameEpisodes(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	for i := range a {
		if a[i] == "" || (i > 0 && a[i] == a[i-1]) || a[i] != b[i] {
			return false
		}
	}
	return true
}

// Resolve requires exact relative paths and sizes, at least one matching
// stable external ID, and a unique manager record/file identity. Candidates
// must be the complete trusted inventory for this service and library.
func Resolve(mapping Mapping, plex File, candidates []File) (Match, error) {
	return resolve(mapping, plex, candidates, false)
}

// ResolvePreview verifies catalog identity and file metadata only. It makes no
// claim about filesystem links or deletion safety.
func ResolvePreview(mapping Mapping, plex File, candidates []File) (Match, error) {
	return resolve(mapping, plex, candidates, true)
}

func resolve(mapping Mapping, plex File, candidates []File, preview bool) (Match, error) {
	if !mapping.Allowed || mapping.Library == "" || mapping.Service == "" ||
		plex.Library != mapping.Library ||
		!((mapping.Service == "radarr" && plex.Kind == "movie") ||
			(mapping.Service == "sonarr" && plex.Kind == "episode")) {
		return Match{}, ErrScope
	}
	rel, ok := relative(mapping.PlexRoot, plex.Path)
	if !ok {
		return Match{}, ErrPath
	}
	var found *File
	for i := range candidates {
		c := &candidates[i]
		if c.Library != mapping.Library || c.Service != mapping.Service {
			continue
		}
		r, valid := relative(mapping.ManagerRoot, c.Path)
		if !valid {
			continue
		}
		if r != rel {
			continue
		}
		if found != nil {
			return Match{}, ErrAmbiguous
		}
		found = c
	}
	if found == nil {
		return Match{}, ErrUnmatched
	}
	if found.Kind != plex.Kind || (plex.Kind == "episode" && len(plex.Episodes) == 0) ||
		(plex.Kind == "movie" && (len(plex.Episodes) != 0 || len(found.Episodes) != 0)) ||
		found.RecordID <= 0 || found.FileID <= 0 {
		return Match{}, ErrEvidence
	}
	for _, c := range candidates {
		if c.Library != mapping.Library || c.Service != mapping.Service {
			continue
		}
		if c.FileID == found.FileID {
			r, valid := relative(mapping.ManagerRoot, c.Path)
			if !valid || r != rel || c.RecordID != found.RecordID {
				return Match{}, ErrAmbiguous
			}
		}
	}
	if !sameIDs(plex.ExternalIDs, found.ExternalIDs) {
		return Match{}, ErrIdentity
	}
	if plex.Size <= 0 || plex.Size != found.Size || !sameEpisodes(plex.Episodes, found.Episodes) ||
		(plex.Identity != "" && found.Identity != "" && plex.Identity != found.Identity) ||
		(!preview && (found.LinkCount < 1 || (found.LinkCount > 1 && !found.SafeOtherLinks))) {
		return Match{}, ErrEvidence
	}
	return Match{RecordID: found.RecordID, FileID: found.FileID, RelativePath: rel, Hardlinked: found.LinkCount > 1}, nil
}
