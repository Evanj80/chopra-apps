package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"

	mgrcatalog "chopra/plex-cleanup/internal/catalog"
	"chopra/plex-cleanup/internal/plex"
)

var errManagerPreview = errors.New("verified manager preview unavailable")

type managerServiceConfig struct {
	URL    string `json:"url"`
	APIKey string `json:"apiKey"`
}
type managerLibraryConfig struct {
	Library     string `json:"library"`
	Service     string `json:"service"`
	PlexRoot    string `json:"plexRoot"`
	ManagerRoot string `json:"managerRoot"`
	LocalRoot   string `json:"localRoot,omitempty"`
}
type managerConfig struct {
	Version   int                             `json:"version"`
	Services  map[string]managerServiceConfig `json:"services"`
	Libraries []managerLibraryConfig          `json:"libraries"`
}
type managerPreview struct {
	clients    map[string]*mgrcatalog.ManagerClient
	libraries  map[string]mgrcatalog.Mapping
	localRoots map[string]string
}

func validManagerRoot(s string) bool {
	return strings.HasPrefix(s, "/") && s != "/" && path.Clean(s) == s && !strings.ContainsAny(s, "\\\x00\r\n")
}
func loadManagerPreview(filename string) (*managerPreview, error) {
	if filename == "" {
		return nil, nil
	}
	if !path.IsAbs(filename) {
		return nil, errManagerPreview
	}
	st, err := os.Lstat(filename)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 1<<20 {
		return nil, errManagerPreview
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return nil, errManagerPreview
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, errManagerPreview
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) || opened.Mode().Perm()&0077 != 0 {
		return nil, errManagerPreview
	}
	var cfg managerConfig
	dec := json.NewDecoder(io.LimitReader(f, (1<<20)+1))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || cfg.Version != 1 || len(cfg.Libraries) == 0 || len(cfg.Libraries) > 100 {
		return nil, errManagerPreview
	}
	p := &managerPreview{clients: map[string]*mgrcatalog.ManagerClient{}, libraries: map[string]mgrcatalog.Mapping{}, localRoots: map[string]string{}}
	for name, s := range cfg.Services {
		c, e := mgrcatalog.NewManagerClient(name, s.URL, s.APIKey, nil)
		if e != nil {
			return nil, errManagerPreview
		}
		p.clients[name] = c
	}
	for _, l := range cfg.Libraries {
		if !keepNumeric(l.Library) || (l.Service != "radarr" && l.Service != "sonarr") || p.clients[l.Service] == nil ||
			!validManagerRoot(l.PlexRoot) || !validManagerRoot(l.ManagerRoot) || (l.LocalRoot != "" && !validManagerRoot(l.LocalRoot)) {
			return nil, errManagerPreview
		}
		if _, exists := p.libraries[l.Library]; exists {
			return nil, errManagerPreview
		}
		p.libraries[l.Library] = mgrcatalog.Mapping{Library: l.Library, Service: l.Service, PlexRoot: l.PlexRoot, ManagerRoot: l.ManagerRoot, Allowed: true}
		p.localRoots[l.Library] = l.LocalRoot
	}
	return p, nil
}
func managerPath(m mgrcatalog.Mapping, p string) (string, bool) {
	if !strings.HasPrefix(p, m.PlexRoot+"/") || path.Clean(p) != p || strings.ContainsAny(p, "\\\x00\r\n") {
		return "", false
	}
	return m.ManagerRoot + strings.TrimPrefix(p, m.PlexRoot), true
}
func episodeCoordinate(season, episode int) string { return fmt.Sprintf("%d:%d", season, episode) }
func previewIdentity(service string, r mgrcatalog.File) string {
	r.Episodes = slices.Clone(r.Episodes)
	slices.Sort(r.Episodes)
	// Only the digest leaves the private evidence layer.
	b, _ := json.Marshal(struct {
		Service, Path      string
		Record, File, Size int64
		IDs                map[string]string
		Episodes           []string
	}{service, r.Path, r.RecordID, r.FileID, r.Size, r.ExternalIDs, r.Episodes})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// inspect returns catalog evidence for the requested Plex leaves. Safe means
// the manager match is verified for preview only. LinkUnknown always remains
// true because this service has no access to the media filesystem.
func (p *managerPreview) inspect(ctx context.Context, client *plex.Client, sections, ids []string) (map[string][]File, error) {
	if p == nil || client == nil || len(ids) == 0 {
		return nil, errManagerPreview
	}
	allowed := map[string]bool{}
	for _, s := range sections {
		if _, ok := p.libraries[s]; !ok || allowed[s] {
			return nil, errManagerPreview
		}
		allowed[s] = true
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		if !keepNumeric(id) || wanted[id] {
			return nil, errManagerPreview
		}
		wanted[id] = true
	}
	evidence, err := client.FileEvidence(ctx, sections)
	if err != nil {
		return nil, errManagerPreview
	}
	playback, err := client.ActivePlayback(ctx)
	if err != nil {
		return nil, errManagerPreview
	}
	playing := map[string]bool{}
	playingSeries := map[string]bool{}
	for _, s := range playback {
		playing[s.RatingKey] = true
		if s.SeriesKey != "" {
			playingSeries[s.SeriesKey] = true
		}
	}
	byID := map[string]plex.Evidence{}
	// A file shared with any unselected episode cannot be previewed safely.
	references := map[string][]plex.Evidence{}
	for _, e := range evidence {
		byID[e.Key] = e
		if e.Kind != "episode" {
			continue
		}
		for _, part := range e.Parts {
			if part.Path != "" {
				k := e.Library + "\x00" + part.Path
				references[k] = append(references[k], e)
			}
		}
	}
	for id := range wanted {
		e, ok := byID[id]
		if !ok || !allowed[e.Library] || !e.Valid || len(e.Parts) == 0 || (e.Kind != "movie" && e.Kind != "episode") {
			return nil, errManagerPreview
		}
	}
	services := map[string]bool{}
	for id := range wanted {
		services[p.libraries[byID[id].Library].Service] = true
	}
	candidates := map[string][]mgrcatalog.File{}
	busy := map[string]map[int64]bool{}
	for service := range services {
		c := p.clients[service]
		if c == nil {
			return nil, errManagerPreview
		}
		queue, e := c.Queue(ctx, service)
		if e != nil {
			return nil, errManagerPreview
		}
		busy[service] = map[int64]bool{}
		for _, q := range queue {
			if service == "radarr" {
				busy[service][q.MovieID] = true
			} else {
				busy[service][q.SeriesID] = true
			}
		}
		if service == "radarr" {
			movies, e := c.RadarrMovies(ctx)
			if e != nil {
				return nil, errManagerPreview
			}
			for library, m := range p.libraries {
				if !allowed[library] || m.Service != service {
					continue
				}
				for _, movie := range movies {
					if movie.MovieFile == nil {
						continue
					}
					f := movie.MovieFile
					external := map[string]string{"tmdb": fmt.Sprint(movie.TMDBID)}
					if movie.IMDBID != "" {
						external["imdb"] = movie.IMDBID
					}
					candidates[library] = append(candidates[library], mgrcatalog.File{Library: library, Service: service, Kind: "movie", Path: f.Path, Size: f.Size, RecordID: movie.ID, FileID: f.ID, ExternalIDs: external})
				}
			}
		} else {
			series, e := c.SonarrSeries(ctx)
			if e != nil {
				return nil, errManagerPreview
			}
			// Limit per-series requests to records whose path or stable ID can
			// intersect the selected library scope.
			for _, s := range series {
				relevant := map[string]bool{}
				for id := range wanted {
					leaf := byID[id]
					m := p.libraries[leaf.Library]
					if m.Service != service {
						continue
					}
					ids, e := mgrcatalog.ParseExternalIDs(leaf.SeriesGUIDs)
					if e != nil {
						return nil, errManagerPreview
					}
					if ids["tvdb"] == fmt.Sprint(s.TVDBID) {
						relevant[leaf.Library] = true
						continue
					}
					for _, part := range leaf.Parts {
						translated, ok := managerPath(m, part.Path)
						if ok && (translated == s.Path || strings.HasPrefix(translated, strings.TrimSuffix(s.Path, "/")+"/")) {
							relevant[leaf.Library] = true
						}
					}
				}
				if len(relevant) == 0 {
					continue
				}
				files, e := c.SonarrFiles(ctx, s.ID)
				if e != nil {
					return nil, errManagerPreview
				}
				eps, e := c.SonarrEpisodes(ctx, s.ID)
				if e != nil {
					return nil, errManagerPreview
				}
				grouped := map[int64][]string{}
				for _, ep := range eps {
					if ep.EpisodeFileID > 0 {
						grouped[ep.EpisodeFileID] = append(grouped[ep.EpisodeFileID], episodeCoordinate(ep.SeasonNumber, ep.EpisodeNumber))
					}
				}
				for library := range relevant {
					for _, f := range files {
						candidates[library] = append(candidates[library], mgrcatalog.File{Library: library, Service: service, Kind: "episode", Path: f.Path, Size: f.Size, RecordID: s.ID, FileID: f.ID, ExternalIDs: map[string]string{"tvdb": fmt.Sprint(s.TVDBID)}, Episodes: grouped[f.ID]})
					}
				}
			}
		}
	}
	out := map[string][]File{}
	for id := range wanted {
		e := byID[id]
		m := p.libraries[e.Library]
		seen := map[string]bool{}
		for _, part := range e.Parts {
			if seen[part.Path] {
				return nil, errManagerPreview
			}
			seen[part.Path] = true
			guid := e.GUIDs
			if e.Kind == "episode" {
				guid = e.SeriesGUIDs
			}
			external, err := mgrcatalog.ParseExternalIDs(guid)
			if err != nil {
				return nil, errManagerPreview
			}
			pf := mgrcatalog.File{Library: e.Library, Kind: e.Kind, Path: part.Path, Size: part.Size, ExternalIDs: external}
			sharedPlaying := playing[id] || (e.Series != "" && playingSeries[e.Series])
			if e.Kind == "episode" {
				refs := references[e.Library+"\x00"+part.Path]
				if len(refs) == 0 {
					return nil, errManagerPreview
				}
				for _, ref := range refs {
					if !wanted[ref.Key] || !ref.Valid || ref.Series != e.Series {
						return nil, errManagerPreview
					}
					pf.Episodes = append(pf.Episodes, episodeCoordinate(ref.Season, ref.Episode))
					sharedPlaying = sharedPlaying || playing[ref.Key]
				}
			}
			match, err := mgrcatalog.ResolvePreview(m, pf, candidates[e.Library])
			if err != nil {
				return nil, errManagerPreview
			}
			var record mgrcatalog.File
			for _, f := range candidates[e.Library] {
				if f.RecordID == match.RecordID && f.FileID == match.FileID {
					record = f
					break
				}
			}
			if record.FileID == 0 {
				return nil, errManagerPreview
			}
			key := fmt.Sprintf("%s:%d:%d", m.Service, match.RecordID, match.FileID)
			fsIdentity := ""
			if p.localRoots[e.Library] != "" {
				fsIdentity, err = p.fileIdentity(e.Library, record.Path, record.Size)
				if err != nil {
					return nil, errManagerPreview
				}
			}
			identity := previewIdentity(m.Service, record)
			if fsIdentity != "" {
				identity = fmt.Sprintf("%x", sha256.Sum256([]byte(identity+":"+fsIdentity)))
			}
			out[id] = append(out[id], File{ID: key, Parent: id, Bytes: part.Size, Managed: true, Identity: identity, Safe: true, LinkUnknown: fsIdentity == "", Playing: sharedPlaying, Importing: busy[m.Service][match.RecordID], Manager: m.Service, ManagerRecordID: match.RecordID, ManagerFileID: match.FileID, Library: e.Library, ManagerPath: record.Path, FilesystemIdentity: fsIdentity})
		}
	}
	return out, nil
}

// fileIdentity checks the configured read-only mount without traversing
// symlinks. Hardlinked files are deliberately ineligible for live removal.
func (p *managerPreview) fileIdentity(library, managerPath string, size int64) (string, error) {
	m, ok := p.libraries[library]
	root := p.localRoots[library]
	if !ok || root == "" || size <= 0 || !strings.HasPrefix(managerPath, m.ManagerRoot+"/") || path.Clean(managerPath) != managerPath {
		return "", errManagerPreview
	}
	rel := strings.TrimPrefix(managerPath, m.ManagerRoot+"/")
	if rel == "" || strings.ContainsAny(rel, "\\\x00\r\n") {
		return "", errManagerPreview
	}
	local := path.Join(root, rel)
	if !strings.HasPrefix(local, root+"/") {
		return "", errManagerPreview
	}
	current := "/"
	parts := strings.Split(strings.TrimPrefix(local, "/"), "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", errManagerPreview
		}
		current = path.Join(current, part)
		st, err := os.Lstat(current)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			return "", errManagerPreview
		}
		if i < len(parts)-1 {
			if !st.IsDir() {
				return "", errManagerPreview
			}
			continue
		}
		if !st.Mode().IsRegular() || st.Size() != size {
			return "", errManagerPreview
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok || sys.Nlink != 1 {
			return "", errManagerPreview
		}
		identity := fmt.Sprintf("%d:%d:%d:%d", sys.Dev, sys.Ino, st.Size(), st.ModTime().UnixNano())
		return fmt.Sprintf("%x", sha256.Sum256([]byte(identity))), nil
	}
	return "", errManagerPreview
}
