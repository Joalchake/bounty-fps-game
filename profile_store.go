package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type profileEntry struct {
	profile *raidProfile
	seats   int
}

type profileStore struct {
	mu       sync.Mutex
	entries  map[string]profileEntry
	load     func(string) (raidFunds, bool, error)
	save     func(string, raidFunds) error
	supplied bool
}

func openProfileStore(dir string) (*profileStore, error) {
	s := &profileStore{entries: make(map[string]profileEntry)}
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		s.load = func(token string) (raidFunds, bool, error) {
			data, err := os.ReadFile(filepath.Join(dir, token+".json"))
			if errors.Is(err, os.ErrNotExist) {
				return raidFunds{}, false, nil
			}
			if err != nil {
				return raidFunds{}, false, err
			}
			var funds raidFunds
			err = json.Unmarshal(data, &funds)
			return funds, true, err
		}
		s.save = func(token string, funds raidFunds) error {
			return saveFunds(filepath.Join(dir, token+".json"), funds)
		}
	}
	return s, nil
}

func (s *profileStore) acquire(credential string) (string, *raidProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var token string
	decoded, decodeErr := hex.DecodeString(credential)
	validCredential := decodeErr == nil && len(decoded) == 24 && credential == strings.ToLower(credential)
	if validCredential {
		if entry, ok := s.entries[credential]; ok {
			if s.save != nil {
				entry.seats++
				s.entries[credential] = entry
			}
			return credential, entry.profile, nil
		}
		if s.load != nil {
			funds, found, err := s.load(credential)
			if err != nil {
				return "", nil, err
			}
			if found {
				return credential, s.track(credential, funds), nil
			}
		}
	}
	if s.supplied && validCredential {
		token = credential
	} else {
		var err error
		token, err = randomToken()
		if err != nil {
			return "", nil, err
		}
	}
	funds := startingFunds()
	if s.save != nil {
		if err := s.save(token, funds); err != nil {
			return "", nil, err
		}
	}
	return token, s.track(token, funds), nil
}

func (s *profileStore) track(token string, funds raidFunds) *raidProfile {
	var save func(raidFunds) error
	if s.save != nil {
		save = func(funds raidFunds) error { return s.save(token, funds) }
	}
	profile := newRaidProfile(funds, save)
	s.entries[token] = profileEntry{profile: profile, seats: 1}
	return profile
}

func (s *profileStore) release(token string) {
	if s.save == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[token]
	if entry.seats <= 1 {
		delete(s.entries, token)
		return
	}
	entry.seats--
	s.entries[token] = entry
}

func saveFunds(path string, funds raidFunds) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".profile-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = json.NewEncoder(file).Encode(funds); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
