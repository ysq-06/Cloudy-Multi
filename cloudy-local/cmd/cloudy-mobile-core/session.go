package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"netease-music-mygo/internal/legacymusic"
	"netease-music-mygo/internal/netease"
)

// Keep provider-specific playback IDs on the core side. Never save stream URLs.
type mobileSession struct {
	Queue  []trackView `json:"queue"`
	Recent []trackView `json:"recent"`
}

type savedSession struct {
	Schema   int
	Session  mobileSession
	Metadata map[int64]music.Track
}

func (s *coreState) sessionPath() string {
	return filepath.Join(filepath.Dir(s.path), "playback-session.json")
}

func (p mobileSession) validate() error {
	if len(p.Queue) == 0 || len(p.Recent) > 100 {
		return badRequest("播放记录长度无效")
	}
	for _, list := range [][]trackView{p.Queue, p.Recent} {
		for _, v := range list {
			if v.ID == 0 || v.Source != source(v.ID) {
				return badRequest("曲目来源不匹配")
			}
		}
	}
	return nil
}

func (s *coreState) readSession(_ *http.Request) (any, error) {
	data, err := os.ReadFile(s.sessionPath())
	if errors.Is(err, os.ErrNotExist) {
		return mobileSession{Queue: []trackView{}, Recent: []trackView{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var saved savedSession
	if json.Unmarshal(data, &saved) != nil || saved.Schema != 1 || saved.Session.validate() != nil {
		return nil, errors.New("无法恢复旧播放队列")
	}
	s.bridge.RestoreTrackMeta(saved.Metadata)
	var originals []netease.Track
	for _, list := range [][]trackView{saved.Session.Queue, saved.Session.Recent} {
		for _, v := range list {
			if v.ID > 0 {
				track, err := trackFromView(v)
				if err != nil {
					return nil, err
				}
				originals = append(originals, track)
			}
		}
	}
	s.bridge.RememberTracks(originals...)
	return saved.Session, nil
}

func (s *coreState) saveSession(r *http.Request) (any, error) {
	var p mobileSession
	if err := decode(r, &p); err != nil {
		return nil, err
	}
	if err := p.validate(); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(p.Queue)+len(p.Recent))
	for _, list := range [][]trackView{p.Queue, p.Recent} {
		for _, v := range list {
			if v.ID < 0 {
				ids = append(ids, v.ID)
			}
		}
	}
	data, err := json.Marshal(savedSession{Schema: 1, Session: p, Metadata: s.bridge.ExportTrackMeta(ids)})
	if err != nil {
		return nil, err
	}
	if err = writeFileAtomic(s.sessionPath(), data); err != nil {
		return nil, err
	}
	return object{"ok": true}, nil
}
