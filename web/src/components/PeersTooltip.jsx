import { useEffect, useRef, useState } from 'react'
import axios from 'axios'
import { Tooltip, withStyles } from '@material-ui/core'
import { useTranslation } from 'react-i18next'
import { peersHost } from 'utils/Hosts'
import { humanizeSpeed } from 'utils/Utils'

const POLL_MS = 2000

const cell = { padding: '2px 6px', whiteSpace: 'nowrap', textAlign: 'left' }

// Speeds are the change of the byte counters between two polls.
function PeerList({ hash }) {
  const { t } = useTranslation()
  const [peers, setPeers] = useState(null)
  const previous = useRef({ time: 0, bytes: {} })

  useEffect(() => {
    let active = true
    const load = () =>
      axios
        .get(peersHost(), { params: { hash } })
        .then(({ data }) => {
          if (!active) return
          const time = Date.now()
          const seconds = (time - previous.current.time) / 1000
          const bytes = {}
          const list = data.map(peer => {
            const key = `${peer.ip}:${peer.port}`
            const before = previous.current.bytes[key]
            bytes[key] = peer
            const rate = field => (before ? Math.max(0, peer[field] - before[field]) / seconds : null)
            return { ...peer, key, down: rate('downloaded'), up: rate('uploaded') }
          })
          previous.current = { time, bytes }
          setPeers(list)
        })
        .catch(() => {})
    load()
    const id = setInterval(load, POLL_MS)
    return () => {
      active = false
      clearInterval(id)
    }
  }, [hash])

  if (!peers) return <div>…</div>
  if (!peers.length) return <div>{t('NoPeers')}</div>

  const speed = value => (value === null ? '…' : humanizeSpeed(value) || '—')

  return (
    <div style={{ maxHeight: '50vh', overflow: 'auto', fontSize: '1.15em' }}>
      <table style={{ borderCollapse: 'collapse' }}>
        <thead>
          <tr>
            <th style={cell}>IP</th>
            <th style={cell}>{t('PeerClient')}</th>
            <th style={cell}>%</th>
            <th style={cell}>↓ {t('PeerDownload')}</th>
            <th style={cell}>↑ {t('PeerUpload')}</th>
          </tr>
        </thead>
        <tbody>
          {peers.map(peer => (
            <tr key={peer.key}>
              <td style={cell}>
                {peer.country && (
                  <img
                    src={`https://flagcdn.com/16x12/${peer.country.toLowerCase()}.png`}
                    alt=''
                    width='16'
                    height='12'
                    style={{ marginRight: 4 }}
                  />
                )}
                {peer.country} {peer.ip}
              </td>
              <td style={cell}>{peer.client || '—'}</td>
              <td style={cell}>{peer.pieces > 0 ? Math.floor((peer.have / peer.pieces) * 100) : '—'}</td>
              <td style={cell}>{speed(peer.down)}</td>
              <td style={cell}>{speed(peer.up)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// the default tooltip is 300px wide, too narrow for the table
const WideTooltip = withStyles({ tooltip: { maxWidth: 'calc(100vw - 16px)' } })(Tooltip)

// The child must be a DOM element. Peers are polled only while the tooltip is open.
export default function PeersTooltip({ hash, children }) {
  return (
    <WideTooltip interactive arrow enterDelay={300} leaveDelay={200} title={<PeerList hash={hash} />}>
      {children}
    </WideTooltip>
  )
}
