package projects

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"

	"github.com/bobcob7/workspaces/internal/wiki"
)

const (
	projectVersion      = 1
	projectsDirName     = "projects"
	projectFileName     = "project.toml"
	maxDescriptionRunes = 200
)

// Project is a registry entry: a named wiki shared by the workspaces tagged
// with it.
type Project struct {
	Name, Description string
	CreatedAt         time.Time
}

type projectFile struct {
	Version     int       `toml:"version"`
	Name        string    `toml:"name"`
	Description string    `toml:"description"`
	CreatedAt   time.Time `toml:"created_at"`
}

// Ensure returns the registry entry for name, creating it with an empty
// description when it does not exist yet.
func Ensure(wikiDir, name string, now time.Time) (Project, error) {
	project, ok, err := readProject(wikiDir, name)
	if err != nil || ok {
		return project, err
	}
	return createProject(wikiDir, name, "", now)
}

// Add creates the registry entry for name. It returns an error wrapping
// wiki.ErrExists when the project is already registered.
func Add(wikiDir, name, description string, now time.Time) (Project, error) {
	if err := checkDescription(description); err != nil {
		return Project{}, err
	}
	_, ok, err := readProject(wikiDir, name)
	if err != nil {
		return Project{}, err
	}
	if ok {
		return Project{}, fmt.Errorf("project %s: %w", name, wiki.ErrExists)
	}
	return createProject(wikiDir, name, description, now)
}

// List returns the registered projects sorted by name. A project directory
// whose record is bad is skipped with a warning; one without a record is
// skipped silently.
func List(wikiDir string) ([]Project, []string, error) {
	projects := []Project{}
	warnings := []string{}
	root, err := os.OpenRoot(wikiDir)
	if errors.Is(err, fs.ErrNotExist) {
		return projects, warnings, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("opening %s: %w", wikiDir, err)
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), projectsDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return projects, warnings, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("listing projects in %s: %w", wikiDir, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		project, ok, err := readProject(wikiDir, entry.Name())
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skipping project %s: %v", entry.Name(), err))
			continue
		}
		if ok {
			projects = append(projects, project)
		}
	}
	return projects, warnings, nil
}

// readProject reads the record of name; ok is false when it has none.
func readProject(wikiDir, name string) (Project, bool, error) {
	if !wiki.ValidProjectName(name) {
		return Project{}, false, fmt.Errorf("project name %q: %w", name, wiki.ErrInvalid)
	}
	data, ok, err := readIfExists(wikiDir, filepath.Join(projectsDirName, name, projectFileName))
	if err != nil || !ok {
		return Project{}, false, err
	}
	project, err := decodeProject(data, name)
	if err != nil {
		return Project{}, false, err
	}
	return project, true, nil
}

func createProject(wikiDir, name, description string, now time.Time) (Project, error) {
	dir := filepath.Join(wikiDir, projectsDirName, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Project{}, fmt.Errorf("creating project %s: %w", name, err)
	}
	project := Project{Name: name, Description: description, CreatedAt: now.UTC().Truncate(time.Second)}
	file := projectFile{
		Version:     projectVersion,
		Name:        project.Name,
		Description: project.Description,
		CreatedAt:   project.CreatedAt,
	}
	if err := writeTOML(filepath.Join(dir, projectFileName), file); err != nil {
		return Project{}, err
	}
	return project, nil
}

func decodeProject(data []byte, name string) (Project, error) {
	var file projectFile
	meta, err := toml.Decode(string(data), &file)
	if err != nil {
		return Project{}, fmt.Errorf("parsing project %s: %w: %w", name, wiki.ErrInvalid, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return Project{}, fmt.Errorf("parsing project %s: unknown key %s: %w", name, undecoded[0], wiki.ErrInvalid)
	}
	if file.Version != projectVersion {
		return Project{}, fmt.Errorf("parsing project %s: version %d is not %d: %w", name, file.Version, projectVersion, wiki.ErrInvalid)
	}
	if file.Name != name {
		return Project{}, fmt.Errorf("parsing project %s: record names %q: %w", name, file.Name, wiki.ErrInvalid)
	}
	if err := checkDescription(file.Description); err != nil {
		return Project{}, fmt.Errorf("parsing project %s: %w", name, err)
	}
	return Project{Name: file.Name, Description: file.Description, CreatedAt: file.CreatedAt}, nil
}

func checkDescription(description string) error {
	if utf8.RuneCountInString(description) > maxDescriptionRunes {
		return fmt.Errorf("project description is longer than %d runes: %w", maxDescriptionRunes, wiki.ErrInvalid)
	}
	return nil
}
