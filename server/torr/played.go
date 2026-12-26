package torr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"server/log"
	"server/settings"
)

// When each torrent was last played, hash -> unix time. Kept next to the database.
var muPlayed sync.Mutex

func playedPath() string {
	return filepath.Join(settings.Path, "played.json")
}

func readPlayed() map[string]int64 {
	list := map[string]int64{}
	if buf, err := os.ReadFile(playedPath()); err == nil {
		if err := json.Unmarshal(buf, &list); err != nil {
			log.TLogln("Error read last played:", err)
		}
	}
	return list
}

func loadPlayed() map[string]int64 {
	muPlayed.Lock()
	defer muPlayed.Unlock()
	return readPlayed()
}

func setPlayed(hash string) {
	if settings.ReadOnly {
		return
	}
	muPlayed.Lock()
	defer muPlayed.Unlock()
	list := readPlayed()
	now := time.Now().Unix()
	// players send many range requests, one write a minute is enough
	if now-list[hash] < 60 {
		return
	}
	list[hash] = now
	buf, err := json.Marshal(list)
	if err == nil {
		err = os.WriteFile(playedPath(), buf, 0o666)
	}
	if err != nil {
		log.TLogln("Error save last played:", err)
	}
}
