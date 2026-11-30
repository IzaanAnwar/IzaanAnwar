package archive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
)

type History struct {
	Directory string
	ID        string
	Created   string
	Years     map[int]Snapshot
}

type Store struct {
	Root      string
	Histories map[string]*History
}

func Load(root string) (*Store, error) {
	store := &Store{Root: root, Histories: make(map[string]*History)}
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, err
	}

	seenDirectories := map[string]bool{}
	for _, dir := range dirs {
		if !dir.IsDir() || !config.ValidLogin(dir.Name()) {
			continue
		}
		key := strings.ToLower(dir.Name())
		if seenDirectories[key] {
			return nil, fmt.Errorf("duplicate archive directory %s", dir.Name())
		}
		seenDirectories[key] = true
		files, err := os.ReadDir(filepath.Join(root, dir.Name()))
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
				continue
			}
			year, err := strconv.Atoi(strings.TrimSuffix(file.Name(), ".json"))
			if err != nil || file.Name() != strconv.Itoa(year)+".json" {
				return nil, fmt.Errorf("invalid year filename %s/%s", dir.Name(), file.Name())
			}
			path := filepath.Join(root, dir.Name(), file.Name())
			snapshot, err := readSnapshot(path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if snapshot.Year != year {
				return nil, fmt.Errorf("%s: year does not match filename", path)
			}
			history := store.Histories[key]
			if history == nil {
				history = &History{Directory: dir.Name(), ID: snapshot.AccountID,
					Created: snapshot.AccountCreatedDate, Years: make(map[int]Snapshot)}
				for _, existing := range store.Histories {
					if existing.ID == history.ID {
						return nil, fmt.Errorf("archive ID %s appears in multiple directories", history.ID)
					}
				}
				store.Histories[key] = history
			}
			if history.ID != snapshot.AccountID || history.Created != snapshot.AccountCreatedDate {
				return nil, fmt.Errorf("%s: archive identity metadata disagrees across years", path)
			}
			history.Years[year] = snapshot
		}
	}
	return store, nil
}

func readSnapshot(path string) (Snapshot, error) {
	var snapshot Snapshot
	data, err := os.ReadFile(path)
	if err != nil {
		return snapshot, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return snapshot, err
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return snapshot, errors.New("unexpected trailing JSON")
	}
	return snapshot, snapshot.Validate()
}

func (s *Store) Match(account config.Account) (*History, error) {
	byLogin := s.Histories[strings.ToLower(account.Username)]
	if byLogin != nil && account.ID != "" && account.ID != byLogin.ID {
		return nil, fmt.Errorf("%s is already the archive directory for another account ID", account.Username)
	}
	if account.ID != "" {
		return s.ByID(account.ID), nil
	}
	if byLogin != nil {
		return byLogin, nil
	}
	var match *History
	for _, history := range s.Histories {
		for _, snapshot := range history.Years {
			if strings.EqualFold(snapshot.Username, account.Username) {
				if match != nil && match != history {
					return nil, fmt.Errorf("multiple histories used %s; specify the stable account ID", account.Username)
				}
				match = history
			}
		}
	}
	return match, nil
}

func (s *Store) ByID(id string) *History {
	for _, history := range s.Histories {
		if history.ID == id {
			return history
		}
	}
	return nil
}

func (s *Store) Save(directory string, snapshot Snapshot) error {
	if !config.ValidLogin(directory) {
		return fmt.Errorf("invalid archive directory %q", directory)
	}
	if err := snapshot.Validate(); err != nil {
		return err
	}
	key := strings.ToLower(directory)
	history := s.Histories[key]
	if history != nil && (history.ID != snapshot.AccountID || history.Created != snapshot.AccountCreatedDate) {
		return errors.New("cannot change archive identity metadata")
	}
	if existing := s.ByID(snapshot.AccountID); existing != nil && existing != history {
		return errors.New("cannot store the same account under another archive directory")
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.Root, directory, strconv.Itoa(snapshot.Year)+".json")
	if err := WriteFile(path, append(data, '\n')); err != nil {
		return err
	}
	if history == nil {
		history = &History{Directory: directory, ID: snapshot.AccountID,
			Created: snapshot.AccountCreatedDate, Years: make(map[int]Snapshot)}
		s.Histories[key] = history
	}
	history.Years[snapshot.Year] = snapshot
	return nil
}
