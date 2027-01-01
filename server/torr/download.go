package torr

import (
	"context"
	"encoding/json"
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

// downloadWindow is how much of a file is asked for at once. A piece that is
// slow to arrive keeps its place in the window while the others move on.
const downloadWindow = 256 << 20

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
	// set only for an idle file that the disk has no room for
	NeedSpace int64 `json:"need_space,omitempty"`
	FreeSpace int64 `json:"free_space,omitempty"`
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

	if !fitsOnDisk(file) {
		return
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
	// nothing to read: the player asks for the file again on every seek
	if completedBytes(file) >= file.Length() {
		setPending(hash, index, false)
		return
	}
	// files queued earlier may have used up the space
	if !fitsOnDisk(file) {
		setPending(hash, index, false)
		return
	}
	job.running.Store(true)
	t.AddExpiredTime(time.Hour * 24)
	log.TLogln("Download start:", file.DisplayPath(), hash)

	// Ask for a window of unfinished pieces and let it slide as they complete.
	// file.Download() would mark every piece at once ("seek thrashing" on HDD
	// storage). A reader walking the file is not used either: it reads again
	// everything that is on disk already, and one slow piece stops it and with it
	// the whole download.
	first := int(file.Offset() / t.Info().PieceLength)
	limit := max(int(downloadWindow/t.Info().PieceLength), 4)
	wanted := map[int]bool{}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		t.muTorrent.Lock()
		closed = t.Stat == state.TorrentClosed
		t.muTorrent.Unlock()
		if closed {
			// stays pending, ResumeDownloads continues it
			log.TLogln("Download interrupted: torrent closed", file.DisplayPath())
			return
		}

		missing := missingPieces(file.State(), limit)
		if len(missing) == 0 {
			break
		}
		for n, i := range missing {
			piece := first + i
			if wanted[piece] {
				continue
			}
			// the start of the window first, it is what a player reaches next
			priority := torrent.PiecePriorityNormal
			if n < 4 {
				priority = torrent.PiecePriorityHigh
			}
			t.Torrent.Piece(piece).SetPriority(priority)
			wanted[piece] = true
		}

		select {
		case <-ctx.Done():
			// stopped by the user: take the request back
			for piece := range wanted {
				t.Torrent.Piece(piece).SetPriority(torrent.PiecePriorityNone)
			}
			log.TLogln("Download stopped:", ctx.Err(), file.DisplayPath())
			return
		case <-ticker.C:
		}
	}

	setPending(hash, index, false)
	log.TLogln("Download complete:", file.DisplayPath(), hash)
}

// missingPieces returns up to limit unfinished pieces of a file, numbered from
// the file's first piece.
func missingPieces(states []torrent.FilePieceState, limit int) []int {
	missing := []int{}
	for i, ps := range states {
		if len(missing) == limit {
			break
		}
		if !ps.Complete {
			missing = append(missing, i)
		}
	}
	return missing
}

// DownloadFrom downloads the opened file and queues the video files that follow
// it (the next episodes), in order. A follower is queued only once while the
// torrent is loaded, so that stopping it is not undone by the next request of
// the player.
func (t *Torrent) DownloadFrom(index int) {
	go t.DownloadFileByIndex(index)
	for _, f := range t.Status().FileStats {
		if f.Id <= index || utils2.GetMimeType(f.Path) != "video/*" {
			continue
		}
		if _, queued := t.autoQueued.LoadOrStore(f.Id, true); queued {
			continue
		}
		time.Sleep(100 * time.Millisecond) // keeps the queue in file order
		go t.DownloadFileByIndex(f.Id)
	}
}

// fitsOnDisk reports whether the rest of the file can be downloaded without
// filling the disk.
func fitsOnDisk(file *torrent.File) bool {
	remaining := file.Length() - completedBytes(file)
	free := torrstor.FreeSpace(settings.BTsets.TorrentsSavePath)
	if lacksSpace(remaining, free) {
		log.TLogln("Download skipped: not enough free disk for", file.DisplayPath(),
			"need:", utils2.Format(float64(remaining)), "free:", utils2.Format(float64(free)))
		return false
	}
	return true
}

// lacksSpace reports whether downloading the remaining bytes would leave less
// than the reserve free. A negative free means it is unknown.
func lacksSpace(remaining, free int64) bool {
	return remaining > 0 && free >= 0 && free-remaining < diskFreeReserve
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
	free := torrstor.FreeSpace(settings.BTsets.TorrentsSavePath)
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
		} else if remaining := item.Length - item.Completed; lacksSpace(remaining, free) {
			item.NeedSpace = remaining + diskFreeReserve
			item.FreeSpace = free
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
