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
