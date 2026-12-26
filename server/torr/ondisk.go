package torr

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"server/log"
	"server/settings"

	"github.com/anacrolix/torrent/metainfo"
)

// DiskItem is a torrent that has downloaded data on disk.
type DiskItem struct {
	Hash   string `json:"hash"`
	Title  string `json:"title"`
	Pinned bool   `json:"pinned"`
	OnDisk int64  `json:"on_disk"`
	Size   int64  `json:"size"`
	// unix time, 0 if unknown
	DownloadedAt int64 `json:"downloaded_at"`
	PlayedAt     int64 `json:"played_at"`
}

// ListOnDisk scans the disk cache, without loading any torrent.
func ListOnDisk() []DiskItem {
	list := []DiskItem{}
	if !settings.BTsets.UseDisk || settings.BTsets.TorrentsSavePath == "" {
		return list
	}
	dirs, err := os.ReadDir(settings.BTsets.TorrentsSavePath)
	if err != nil {
		log.TLogln("Error read cache dir:", err)
		return list
	}
	torrents := ListTorrentsDB()
	played := loadPlayed()
	for _, dir := range dirs {
		if !dir.IsDir() || !isHash(dir.Name()) {
			continue
		}
		item := DiskItem{Hash: dir.Name(), Title: dir.Name(), PlayedAt: played[dir.Name()]}
		files, _ := os.ReadDir(filepath.Join(settings.BTsets.TorrentsSavePath, dir.Name()))
		for _, f := range files {
			if info, err := f.Info(); err == nil {
				item.OnDisk += info.Size()
				// pieces are only written while downloading
				item.DownloadedAt = max(item.DownloadedAt, info.ModTime().Unix())
			}
		}
		if item.OnDisk == 0 {
			continue
		}
		if t, ok := torrents[metainfo.NewHashFromHex(dir.Name())]; ok {
			item.Title = t.Title
			item.Pinned = t.KeepFiles
			item.Size = t.Size
		}
		list = append(list, item)
	}
	slices.SortFunc(list, func(a, b DiskItem) int { return int(b.OnDisk - a.OnDisk) })
	return list
}

func isHash(name string) bool {
	_, err := hex.DecodeString(name)
	return len(name) == 40 && err == nil
}

// unload drops an active torrent so that its files can be removed safely.
func unload(hash metainfo.Hash) error {
	t := bts.GetTorrent(hash)
	if t == nil {
		return nil
	}
	t.stopAllDownloads()
	closed := t.closed
	if !bts.RemoveTorrent(hash) {
		return errors.New("torrent is in use")
	}
	<-closed
	return nil
}

// DeleteFromDisk removes all downloaded data of a torrent. The torrent stays in
// the list and is no longer pinned.
func DeleteFromDisk(hashHex string) error {
	if settings.ReadOnly {
		return errors.New("read-only mode")
	}
	if !isHash(hashHex) {
		return errors.New("wrong hash")
	}
	hash := metainfo.NewHashFromHex(hashHex)
	if db := GetTorrentDB(hash); db != nil {
		keep := false
		SetTorrent(hash.HexString(), db.Title, db.Poster, db.Category, "", &keep)
	}
	clearPending(hash.HexString())
	if err := unload(hash); err != nil {
		return err
	}
	dir := filepath.Join(settings.BTsets.TorrentsSavePath, hash.HexString())
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
			return err
		}
	}
	return os.Remove(dir)
}

// DeleteFile removes the downloaded data of one file of a torrent. A piece shared
// with a neighbouring file that is fully downloaded is kept, so that the
// neighbour stays complete.
func DeleteFile(hashHex string, index int) error {
	if settings.ReadOnly {
		return errors.New("read-only mode")
	}
	if !isHash(hashHex) {
		return errors.New("wrong hash")
	}
	t := GetTorrent(hashHex)
	if t == nil || !t.GotInfo() || t.Torrent == nil {
		return errors.New("torrent is not loaded")
	}
	file := t.findFileIndex(index)
	if file == nil || file.Length() == 0 {
		return errors.New("file not found")
	}

	length := t.Info().PieceLength
	first := file.Offset() / length
	last := (file.Offset() + file.Length() - 1) / length
	keep := map[int64]bool{}
	for _, other := range t.Files() {
		if other.Path() == file.Path() || other.Length() == 0 || completedBytes(other) < other.Length() {
			continue
		}
		keep[other.Offset()/length] = true
		keep[(other.Offset()+other.Length()-1)/length] = true
	}

	t.StopDownload(index)
	hash := t.Hash()
	if err := unload(hash); err != nil {
		return err
	}
	dir := filepath.Join(settings.BTsets.TorrentsSavePath, hash.HexString())
	for piece := first; piece <= last; piece++ {
		if keep[piece] {
			continue
		}
		err := os.Remove(filepath.Join(dir, strconv.FormatInt(piece, 10)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	go ResumeDownloads() // other files of this torrent may still be queued
	return nil
}
