import { useState } from 'react'
import axios from 'axios'
import { Button, DialogActions, DialogContent, DialogTitle, ListItemIcon, ListItemText } from '@material-ui/core'
import { StyledDialog, StyledMenuButtonWrapper } from 'style/CustomMaterialUiStyles'
import { Speed as SpeedIcon } from '@material-ui/icons'
import { useTranslation } from 'react-i18next'
import { diagnosticsHost } from 'utils/Hosts'
import { humanizeSize, isStandaloneApp } from 'utils/Utils'
import useOnStandaloneAppOutsideClick from 'utils/useOnStandaloneAppOutsideClick'

// bytes per second as MB/s plus Mbit/s, the unit internet plans are sold in
const formatSpeed = bytes => `${(bytes / 1e6).toFixed(1)} MB/s (${Math.round((bytes * 8) / 1e6)} Mbit/s)`

export default function Diagnostics({ isOffline, isLoading }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [running, setRunning] = useState(false)
  const [info, setInfo] = useState(null)
  const [test, setTest] = useState(null)
  const [failed, setFailed] = useState(false)
  const closeDialog = () => setOpen(false)

  const ref = useOnStandaloneAppOutsideClick(closeDialog)

  // IP, disk and torrents arrive at once, the speed test follows seconds later
  const run = () => {
    setRunning(true)
    setFailed(false)
    setInfo(null)
    setTest(null)
    axios
      .get(diagnosticsHost())
      .then(({ data }) => setInfo(data))
      .catch(() => setFailed(true))
    axios
      .get(diagnosticsHost(), { params: { speed: '' } })
      .then(({ data }) => setTest(data))
      .catch(() => setTest({}))
      .finally(() => setRunning(false))
  }

  const openDialog = () => {
    setOpen(true)
    if (!running) run()
  }

  let speedText = t('DiagnosticsRunning')
  if (test) speedText = test.speed ? formatSpeed(test.speed) : test.speed_error || t('DiagnosticsFailed')

  return (
    <>
      <StyledMenuButtonWrapper disabled={isOffline || isLoading} button onClick={openDialog}>
        {isStandaloneApp ? (
          <>
            <SpeedIcon />
            <div>{t('Diagnostics')}</div>
          </>
        ) : (
          <>
            <ListItemIcon>
              <SpeedIcon />
            </ListItemIcon>

            <ListItemText primary={t('Diagnostics')} />
          </>
        )}
      </StyledMenuButtonWrapper>

      <StyledDialog open={open} onClose={closeDialog} ref={ref} fullWidth maxWidth='sm'>
        <DialogTitle>{t('Diagnostics')}</DialogTitle>
        <DialogContent>
          <p>
            {t('InternetSpeed')}: <b>{speedText}</b>
          </p>
          {failed && <p>{t('DiagnosticsFailed')}</p>}
          {info && (
            <>
              {info.ip && (
                <p>
                  {t('ExternalIP')}: <b>{info.ip}</b> ({[info.country, info.org].filter(Boolean).join(', ')})
                </p>
              )}
              {info.disk_free !== undefined && (
                <p>
                  {t('DiskFree')}: <b>{humanizeSize(info.disk_free) || `0 ${t('B')}`}</b>
                </p>
              )}
              <p>{t('ActiveTorrents')}:</p>
              {info.torrents.length ? (
                <ul style={{ paddingLeft: 20 }}>
                  {info.torrents.map(({ title, speed, peers, seeders }, i) => (
                    // eslint-disable-next-line react/no-array-index-key
                    <li key={i}>
                      {title}
                      <br />
                      <b>{formatSpeed(speed || 0)}</b>, {t('PeersOnly')}: {peers || 0}, {t('Seeders')}: {seeders || 0}
                    </li>
                  ))}
                </ul>
              ) : (
                <p>—</p>
              )}
            </>
          )}
        </DialogContent>
        <DialogActions>
          <Button variant='outlined' onClick={closeDialog} color='secondary'>
            {t('Close')}
          </Button>
          <Button variant='contained' onClick={run} disabled={running} color='secondary'>
            {t('Repeat')}
          </Button>
        </DialogActions>
      </StyledDialog>
    </>
  )
}
