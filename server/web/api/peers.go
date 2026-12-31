package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"server/torr"
)

// peers lists the connected peers of one torrent.
func peers(c *gin.Context) {
	c.JSON(http.StatusOK, torr.ListPeers(c.Query("hash")))
}

type homePeersJS struct {
	Addresses string `json:"addresses"`
}

// homePeers returns the peers that are added to every torrent.
func homePeers(c *gin.Context) {
	c.JSON(http.StatusOK, torr.HomePeers())
}

// setHomePeers replaces that list.
func setHomePeers(c *gin.Context) {
	var req homePeersJS
	if err := c.ShouldBindJSON(&req); err != nil {
		c.AbortWithError(http.StatusBadRequest, err)
		return
	}
	if err := torr.SetHomePeers(req.Addresses); err != nil {
		c.String(http.StatusBadRequest, err.Error())
		return
	}
	c.Status(http.StatusOK)
}
