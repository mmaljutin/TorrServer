package api

import (
	"errors"
	"net/http"

	sets "server/settings"
	"server/torr"
	"server/torr/storage/torrstor"

	"github.com/gin-gonic/gin"
)

// onDisk godoc
//
//	@Summary	Torrents with downloaded data on disk
//	@Tags		API
//	@Produce	json
//	@Success	200	{object}	object
//	@Router		/ondisk [get]
func onDisk(c *gin.Context) {
	res := gin.H{"items": torr.ListOnDisk()}
	if sets.BTsets.UseDisk {
		if free := torrstor.FreeSpace(sets.BTsets.TorrentsSavePath); free >= 0 {
			res["disk_free"] = free
		}
	}
	c.JSON(200, res)
}

// deleteOnDisk godoc
//
//	@Summary	Delete downloaded data of a torrent, or of one file if index > 0
//	@Tags		API
//	@Accept		json
//	@Param		request	body	downloadsReqJS	true	"hash and optional file index"
//	@Success	200
//	@Router		/ondisk/delete [post]
func deleteOnDisk(c *gin.Context) {
	var req downloadsReqJS
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Hash) != 40 {
		c.AbortWithError(http.StatusBadRequest, errors.New("hash is wrong"))
		return
	}
	var err error
	if req.Index > 0 {
		err = torr.DeleteFile(req.Hash, req.Index)
	} else {
		err = torr.DeleteFromDisk(req.Hash)
	}
	if err != nil {
		c.AbortWithError(http.StatusInternalServerError, err)
		return
	}
	c.Status(200)
}
