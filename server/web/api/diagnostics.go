package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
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

// measureDownload returns bytes per second. A slow link is cut off after 10 s and
// the speed is computed from what has arrived by then.
func measureDownload(parent context.Context) (float64, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, speedTestURL, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, errors.New(resp.Status)
	}
	start := time.Now()
	n, err := io.Copy(io.Discard, resp.Body)
	if err != nil && n == 0 {
		return 0, err
	}
	return float64(n) / time.Since(start).Seconds(), nil
}
