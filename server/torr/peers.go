package torr

import (
	"bytes"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"server/settings"

	"github.com/anacrolix/torrent"
	"github.com/phuslu/iploc"
)

// PeerInfo is one connected peer of a torrent.
type PeerInfo struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
	// two-letter code from the built-in database, empty if unknown
	Country string `json:"country"`
	Client  string `json:"client"`
	Have    int    `json:"have"`
	Pieces  int    `json:"pieces"`
	// data received from and sent to the peer since it connected
	Downloaded int64 `json:"downloaded"`
	Uploaded   int64 `json:"uploaded"`
}

// The torrent library does not export its connections, but its status text
// lists them:
//
//	 1. "-qB4450-nWrRMvgrItdS"   0000000000180005 10.0.0.2:56680-188.17.229.35:42608
//	    last msg: ...
//	    503/1192 completed, 0 pieces touched, good chunks: 73203/73235-0 reqq: ...
var (
	peerHeadLine  = regexp.MustCompile(`^\s*\d+\. (".*")\s+\S+ \S+-([^-\s]+)$`)
	peerStatsLine = regexp.MustCompile(`^\s+(\d+)/(\d+|\?) completed,.* good chunks: \d+/(\d+)-(\d+) `)
)

const chunkSize = 16 << 10

// ListPeers returns the connected peers of an active torrent. It does not load
// the torrent.
func ListPeers(hashHex string) []PeerInfo {
	list := []PeerInfo{}
	if !isHash(hashHex) || bts == nil || bts.client == nil {
		return list
	}
	var status bytes.Buffer
	bts.client.WriteStatus(&status)
	return parsePeers(status.String(), strings.ToLower(hashHex))
}

func parsePeers(status, hashHex string) []PeerInfo {
	list := []PeerInfo{}
	inTorrent := false
	var peer *PeerInfo
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "Infohash: ") {
			inTorrent = strings.TrimSpace(strings.TrimPrefix(line, "Infohash: ")) == hashHex
			peer = nil
			continue
		}
		if !inTorrent {
			continue
		}
		if m := peerHeadLine.FindStringSubmatch(line); m != nil {
			peer = nil
			host, port, err := net.SplitHostPort(m[2])
			if err != nil {
				continue
			}
			peer = &PeerInfo{IP: host, Client: clientName(m[1])}
			peer.Port, _ = strconv.Atoi(port)
			if ip, err := netip.ParseAddr(host); err == nil {
				if code := iploc.IPCountry(ip.Unmap()); code != "ZZ" {
					peer.Country = code
				}
			}
			continue
		}
		if peer == nil {
			continue
		}
		if m := peerStatsLine.FindStringSubmatch(line); m != nil {
			peer.Have, _ = strconv.Atoi(m[1])
			peer.Pieces, _ = strconv.Atoi(m[2])
			received, _ := strconv.ParseInt(m[3], 10, 64)
			sent, _ := strconv.ParseInt(m[4], 10, 64)
			peer.Downloaded = received * chunkSize
			peer.Uploaded = sent * chunkSize
			list = append(list, *peer)
			peer = nil
		}
	}
	slices.SortStableFunc(list, func(a, b PeerInfo) int {
		return int((b.Downloaded + b.Uploaded) - (a.Downloaded + a.Uploaded))
	})
	return list
}

var peerClients = map[string]string{
	"AZ": "Vuze", "BC": "BitComet", "BT": "BitTorrent", "DE": "Deluge", "LT": "libtorrent",
	"lt": "rTorrent", "qB": "qBittorrent", "TR": "Transmission", "TS": "TorrServer",
	"UM": "µTorrent Mac", "UT": "µTorrent", "UW": "µTorrent Web",
}

// clientName reads the client from a quoted peer id like "-TR3000-xxxxxxxxxxxx".
func clientName(quotedID string) string {
	id, err := strconv.Unquote(quotedID)
	if err != nil || len(id) < 8 || id[0] != '-' {
		return ""
	}
	if name, ok := peerClients[id[1:3]]; ok {
		return name
	}
	return id[1:3]
}

// Home peers are clients that trackers and DHT do not report, for example a
// computer in the local network. Every torrent gets them when it is loaded.
// They are stored next to the database, one IP:port per line.
func homePeersPath() string {
	return filepath.Join(settings.Path, "peers.txt")
}

// HomePeers returns the stored list.
func HomePeers() []string {
	buf, err := os.ReadFile(homePeersPath())
	if err != nil {
		return []string{}
	}
	return splitAddresses(string(buf))
}

// SetHomePeers replaces the list and connects the loaded torrents to it.
func SetHomePeers(addresses string) error {
	if settings.ReadOnly {
		return errors.New("read-only mode")
	}
	list := splitAddresses(addresses)
	for _, address := range list {
		if addr, err := netip.ParseAddrPort(address); err != nil || addr.Port() == 0 {
			return errors.New("address must look like 192.168.1.10:51413, got " + address)
		}
	}
	if err := os.WriteFile(homePeersPath(), []byte(strings.Join(list, "\n")), 0o666); err != nil {
		return err
	}
	if bts != nil {
		for _, t := range bts.ListTorrents() {
			if t.Torrent != nil {
				addHomePeers(t.Torrent)
			}
		}
	}
	return nil
}

func splitAddresses(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })
}

func addHomePeers(t *torrent.Torrent) {
	var list []torrent.Peer
	for _, address := range HomePeers() {
		if addr, err := netip.ParseAddrPort(address); err == nil {
			list = append(list, torrent.Peer{IP: net.IP(addr.Addr().Unmap().AsSlice()), Port: int(addr.Port())})
		}
	}
	if len(list) > 0 {
		t.AddPeers(list)
	}
}
