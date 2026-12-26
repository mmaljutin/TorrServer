package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	sets "server/settings"
	"server/torr"
	"server/torr/state"
	"server/torr/storage/torrstor"

	"github.com/gin-gonic/gin"
)

const (
	speedTestURL = "https://speed.cloudflare.com/__down?bytes=50000000"
	ipInfoURL    = "https://ipinfo.io/json"

	speedStreams  = 4
	speedWarmup   = 2 * time.Second
	speedDuration = 8 * time.Second
)

// only one speed test at a time, parallel ones would skew each other
var muDiagnostics sync.Mutex

type diagTorrent struct {
	Title   string  `json:"title"`
	Speed   float64 `json:"speed"`
	Peers   int     `json:"peers"`
	Seeders int     `json:"seeders"`
}

// diagnostics godoc
//
//	@Summary		Quick troubleshooting snapshot
//	@Description	Returns the external IP, free disk space and the speed of working torrents.
//	@Description	With ?speed it measures the internet download speed from the server instead.
//
//	@Tags			API
//
//	@Param			speed	query	string	false	"Run the speed test"
//	@Produce		json
//	@Success		200	{object}	object
//	@Router			/diagnostics [get]
func diagnostics(c *gin.Context) {
	// the speed test takes seconds, so it is a separate request
	if _, ok := c.GetQuery("speed"); ok {
		speedTest(c)
		return
	}

	res := gin.H{}

	var ip struct {
		IP      string `json:"ip"`
		Country string `json:"country"`
		Org     string `json:"org"`
	}
	if err := fetchIPInfo(c.Request.Context(), &ip); err == nil {
		res["ip"] = ip.IP
		res["country"] = ip.Country
		res["org"] = ip.Org
	}

	list := []diagTorrent{}
	for _, t := range torr.ListTorrent() {
		if t.Stat != state.TorrentWorking {
			continue
		}
		st := t.Status()
		list = append(list, diagTorrent{st.Title, st.DownloadSpeed, st.ActivePeers, st.ConnectedSeeders})
	}
	res["torrents"] = list

	if sets.BTsets.UseDisk {
		if free := torrstor.FreeSpace(sets.BTsets.TorrentsSavePath); free >= 0 {
			res["disk_free"] = free
		}
	}

	c.JSON(200, res)
}

func speedTest(c *gin.Context) {
	if !muDiagnostics.TryLock() {
		c.AbortWithStatus(http.StatusTooManyRequests)
		return
	}
	defer muDiagnostics.Unlock()

	speed, err := measureDownload(c.Request.Context())
	if err != nil {
		c.JSON(200, gin.H{"speed_error": err.Error()})
		return
	}
	c.JSON(200, gin.H{"speed": speed})
}

func fetchIPInfo(parent context.Context, out any) error {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ipInfoURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(out)
}

// measureDownload returns bytes per second. It loads the link with several
// streams for a fixed time; the first seconds, while TCP speeds up, are not counted.
func measureDownload(parent context.Context) (float64, error) {
	ctx, cancel := context.WithTimeout(parent, speedWarmup+speedDuration)
	defer cancel()

	var received atomic.Int64
	var lastErr atomic.Value
	var wg sync.WaitGroup
	for range speedStreams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if err := downloadChunk(ctx, &received); err != nil && ctx.Err() == nil {
					lastErr.Store(err.Error())
					return
				}
			}
		}()
	}

	select {
	case <-time.After(speedWarmup):
	case <-ctx.Done():
	}
	skipped, start := received.Load(), time.Now()
	wg.Wait() // returns at the deadline, or earlier if every stream failed
	bytes, elapsed := received.Load()-skipped, time.Since(start).Seconds()

	if bytes <= 0 || elapsed <= 0 {
		if msg, ok := lastErr.Load().(string); ok {
			return 0, errors.New(msg)
		}
		return 0, errors.New("no data received")
	}
	return float64(bytes) / elapsed, nil
}

func downloadChunk(ctx context.Context, received *atomic.Int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, speedTestURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	buf := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(buf)
		received.Add(int64(n))
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
