package torr

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	utils2 "server/utils"

	"server/log"
	"server/settings"
	"server/torr/state"
	"server/torr/storage/torrstor"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
)

const (
	DownloadIdle    = "idle"
	DownloadQueued  = "queued"
	DownloadRunning = "downloading"
	DownloadDone    = "done"
)

type downloadJob struct {
	cancel  context.CancelFunc
	running atomic.Bool
}

type FileDownload struct {
	Id        int    `json:"id"`
	Path      string `json:"path"`
	Completed int64  `json:"completed"`
	Length    int64  `json:"length"`
	State     string `json:"state"`
}

// DownloadFileByIndex downloads the entire file at the given index to disk and
// pins the torrent. Files of one torrent are downloaded one after another;
// repeated calls for a queued or running file are ignored. Unfinished downloads
// are remembered and continued after a restart or a settings save.
func (t *Torrent) DownloadFileByIndex(index int) {
	t.muTorrent.Lock()
	closed := t.Stat == state.TorrentClosed
	t.muTorrent.Unlock()
	if closed || t.Torrent == nil {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	job := &downloadJob{cancel: cancel}
	if _, busy := t.downloading.LoadOrStore(index, job); busy {
		return
	}
	defer t.downloading.CompareAndDelete(index, job)

	file := t.findFileIndex(index)
	if file == nil {
		log.TLogln("Download: file not found index", index, t.Hash().HexString())
		return
	}

	// Disk-space guard: don't start a full download that would fill the disk.
	if remaining := file.Length() - completedBytes(file); remaining > 0 {
		free := torrstor.FreeSpace(settings.BTsets.TorrentsSavePath)
		if free >= 0 && free-remaining < diskFreeReserve {
			log.TLogln("Download skipped: not enough free disk for", file.DisplayPath(),
				"need:", utils2.Format(float64(remaining)), "free:", utils2.Format(float64(free)))
			return
		}
	}

	// Pin the torrent so downloaded pieces persist on disk and are never evicted by
	// the LRU cache — otherwise a file larger than the cache re-downloads forever.
	if !t.KeepFiles {
		t.KeepFiles = true
		if t.cache != nil {
			t.cache.SetKeepFiles(true)
		}
		AddTorrentDB(t)
	}

	hash := t.Hash().HexString()
	setPending(hash, index, true)

	t.AddExpiredTime(time.Hour * 24) // keep torrent alive while queued
	t.muDownload.Lock()
	defer t.muDownload.Unlock()
	if ctx.Err() != nil {
		return
	}
	job.running.Store(true)
	t.AddExpiredTime(time.Hour * 24)
	log.TLogln("Download start:", file.DisplayPath(), hash)

	// Walk the file sequentially via a reader instead of file.Download(), which
	// marks every piece Normal priority at once and lets anacrolix pull them
	// out of order ("seek thrashing" on HDD storage).
	reader := file.NewReader()
	if reader == nil {
		log.TLogln("Download: null reader for", file.DisplayPath())
		return
	}
	defer reader.Close()
	reader.SetResponsive()
	reader.SetReadahead(t.Info().PieceLength * 4)

	tmp := make([]byte, 32768)
	for {
		t.muTorrent.Lock()
		closed = t.Stat == state.TorrentClosed
		t.muTorrent.Unlock()
		if closed {
			// stays pending, ResumeDownloads continues it
			log.TLogln("Download interrupted: torrent closed", file.DisplayPath())
			return
		}

		if _, err := reader.ReadContext(ctx, tmp); err != nil {
			if err == io.EOF {
				break
			}
			log.TLogln("Download stopped:", err, file.DisplayPath())
			return
		}
	}

	setPending(hash, index, false)
	log.TLogln("Download complete:", file.DisplayPath(), hash)
}

// StopDownload cancels a queued or running download. Downloaded data is kept.
func (t *Torrent) StopDownload(index int) {
	if job, ok := t.downloading.LoadAndDelete(index); ok {
		job.(*downloadJob).cancel()
	}
	setPending(t.Hash().HexString(), index, false)
}

func (t *Torrent) stopAllDownloads() {
	t.downloading.Range(func(key, value any) bool {
		value.(*downloadJob).cancel()
		t.downloading.Delete(key)
		return true
	})
}

// DownloadStates reports, per file, how much is on disk and what is happening.
func (t *Torrent) DownloadStates() []FileDownload {
	list := []FileDownload{}
	if t.Torrent == nil || t.Info() == nil {
		return list
	}
	files := map[string]*torrent.File{}
	for _, f := range t.Files() {
		files[f.Path()] = f
	}
	for _, st := range t.Status().FileStats {
		file := files[st.Path]
		if file == nil {
			continue
		}
		item := FileDownload{Id: st.Id, Path: st.Path, Completed: completedBytes(file), Length: file.Length(), State: DownloadIdle}
		if item.Completed >= item.Length {
			item.State = DownloadDone
		} else if job, ok := t.downloading.Load(st.Id); ok {
			item.State = DownloadQueued
			if job.(*downloadJob).running.Load() {
				item.State = DownloadRunning
			}
		}
		list = append(list, item)
	}
	return list
}

func completedBytes(file *torrent.File) int64 {
	var completed int64
	for _, ps := range file.State() {
		if ps.Complete {
			completed += ps.Bytes
		}
	}
	return completed
}

// ResumeDownloads continues downloads that were interrupted by a restart or a
// settings save.
func ResumeDownloads() {
	if !settings.BTsets.UseDisk {
		return
	}
	for hashHex, ids := range loadPending() {
		db := GetTorrentDB(metainfo.NewHashFromHex(hashHex))
		if db == nil {
			clearPending(hashHex)
			continue
		}
		go func() {
			t, err := AddTorrent(db.TorrentSpec, db.Title, db.Poster, db.Data, db.Category)
			if err != nil {
				log.TLogln("Resume download:", err)
				return
			}
			t.Timestamp = db.Timestamp
			t.Size = db.Size
			if !t.GotInfo() {
				return
			}
			slices.Sort(ids)
			for _, id := range ids {
				go t.DownloadFileByIndex(id)
				time.Sleep(time.Second) // keeps the queue in file order
			}
		}()
	}
}

// The list of unfinished downloads lives next to the database: hash -> file ids.
var muPending sync.Mutex

func pendingPath() string {
	return filepath.Join(settings.Path, "downloads.json")
}

func readPending() map[string][]int {
	list := map[string][]int{}
	if buf, err := os.ReadFile(pendingPath()); err == nil {
		if err := json.Unmarshal(buf, &list); err != nil {
			log.TLogln("Error read pending downloads:", err)
		}
	}
	return list
}

func writePending(list map[string][]int) {
	if settings.ReadOnly {
		return
	}
	buf, err := json.Marshal(list)
	if err == nil {
		err = os.WriteFile(pendingPath(), buf, 0o666)
	}
	if err != nil {
		log.TLogln("Error save pending downloads:", err)
	}
}

func loadPending() map[string][]int {
	muPending.Lock()
	defer muPending.Unlock()
	return readPending()
}

func setPending(hash string, index int, pending bool) {
	muPending.Lock()
	defer muPending.Unlock()
	list := readPending()
	ids := slices.DeleteFunc(list[hash], func(id int) bool { return id == index })
	if pending {
		ids = append(ids, index)
	}
	if len(ids) == 0 {
		delete(list, hash)
	} else {
		list[hash] = ids
	}
	writePending(list)
}

func clearPending(hash string) {
	muPending.Lock()
	defer muPending.Unlock()
	list := readPending()
	delete(list, hash)
	writePending(list)
}
