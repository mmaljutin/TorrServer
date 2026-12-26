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
  const [result, setResult] = useState(null)
  const [failed, setFailed] = useState(false)
  const closeDialog = () => setOpen(false)

  const ref = useOnStandaloneAppOutsideClick(closeDialog)

  const run = () => {
    setRunning(true)
    setFailed(false)
    setResult(null)
    axios
      .get(diagnosticsHost())
      .then(({ data }) => setResult(data))
      .catch(() => setFailed(true))
      .finally(() => setRunning(false))
  }

  const openDialog = () => {
    setOpen(true)
    if (!running) run()
  }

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
          {running && <p>{t('DiagnosticsRunning')}</p>}
          {failed && <p>{t('DiagnosticsFailed')}</p>}
          {result && (
            <>
              <p>
                {t('InternetSpeed')}:{' '}
                <b>{result.speed ? formatSpeed(result.speed) : result.speed_error || t('DiagnosticsFailed')}</b>
              </p>
              {result.ip && (
                <p>
                  {t('ExternalIP')}: <b>{result.ip}</b> ({[result.country, result.org].filter(Boolean).join(', ')})
                </p>
              )}
              {result.disk_free !== undefined && (
                <p>
                  {t('DiskFree')}: <b>{humanizeSize(result.disk_free) || `0 ${t('B')}`}</b>
                </p>
              )}
              <p>{t('ActiveTorrents')}:</p>
              {result.torrents.length ? (
                <ul>
                  {result.torrents.map(({ title, speed, peers, seeders }, i) => (
                    // eslint-disable-next-line react/no-array-index-key
                    <li key={i}>
                      {title}
                      <br />
                      <b>{formatSpeed(speed || 0)}</b>, {t('Peers')}: {peers || 0}, {t('Seeders')}: {seeders || 0}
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
