package api

import (
	"errors"
	"net/http"

	"server/torr"

	"github.com/gin-gonic/gin"
)

type downloadsReqJS struct {
	Hash  string `json:"hash"`
	Index int    `json:"index"`
}

// downloadStates godoc
//
//	@Summary	Per-file download state of a torrent
//	@Tags		API
//	@Param		hash	query	string	true	"Torrent hash"
//	@Produce	json
//	@Success	200	{object}	object
//	@Router		/downloads [get]
func downloadStates(c *gin.Context) {
	hash := c.Query("hash")
	if len(hash) != 40 {
		c.AbortWithError(http.StatusBadRequest, errors.New("hash is wrong"))
		return
	}
	tor := torr.GetTorrent(hash)
	if tor == nil {
		c.Status(http.StatusNotFound)
		return
	}
	files := tor.DownloadStates()
	var speed float64
	if len(files) > 0 {
		speed = tor.Status().DownloadSpeed
	}
	c.JSON(200, gin.H{"files": files, "speed": speed})
}

// stopDownload godoc
//
//	@Summary	Stop downloading a file, keeping what is already on disk
//	@Tags		API
//	@Accept		json
//	@Param		request	body	downloadsReqJS	true	"hash and file index"
//	@Success	200
//	@Router		/downloads/stop [post]
func stopDownload(c *gin.Context) {
	var req downloadsReqJS
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Hash) != 40 {
		c.AbortWithError(http.StatusBadRequest, errors.New("hash is wrong"))
		return
	}
	if tor := torr.GetTorrent(req.Hash); tor != nil && tor.Torrent != nil {
		tor.StopDownload(req.Index)
	}
	c.Status(200)
}
