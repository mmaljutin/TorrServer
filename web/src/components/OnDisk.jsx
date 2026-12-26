import { useCallback, useEffect, useState } from 'react'
import axios from 'axios'
import {
  Button,
  DialogActions,
  DialogContent,
  DialogTitle,
  LinearProgress,
  ListItemIcon,
  ListItemText,
} from '@material-ui/core'
import { StyledDialog, StyledMenuButtonWrapper } from 'style/CustomMaterialUiStyles'
import { Storage as StorageIcon } from '@material-ui/icons'
import { useTranslation } from 'react-i18next'
import { onDiskHost } from 'utils/Hosts'
import { humanizeSize, isStandaloneApp } from 'utils/Utils'
import useOnStandaloneAppOutsideClick from 'utils/useOnStandaloneAppOutsideClick'

import useDownloads from './DialogTorrentDetailsContent/Table/useDownloads'

const percentOf = (part, whole) => (whole > 0 ? Math.min(100, Math.floor((part / whole) * 100)) : 0)

const rowStyle = { display: 'flex', alignItems: 'center', gap: 8, justifyContent: 'space-between' }

const deleteFromDisk = (hash, index) => axios.post(`${onDiskHost()}/delete`, { hash, index })

// Files of one torrent. Opening it loads the torrent on the server.
function Files({ hash, onChanged }) {
  const { t } = useTranslation()
  const { downloads } = useDownloads(hash)
  const [busy, setBusy] = useState(false)
  const files = Object.values(downloads)

  if (!files.length) return <p>{t('LoadingFiles')}</p>

  const remove = ({ id, path }) => {
    // eslint-disable-next-line no-alert
    if (!window.confirm(`${t('DeleteFileConfirm')}\n${path}`)) return
    setBusy(true)
    deleteFromDisk(hash, id)
      // eslint-disable-next-line no-alert
      .catch(() => window.alert(t('DeleteFailed')))
      .finally(() => {
        setBusy(false)
        onChanged()
      })
  }

  return files.map(file => (
    <div key={file.id} style={{ ...rowStyle, margin: '6px 0 6px 16px' }}>
      <div style={{ wordBreak: 'break-word' }}>
        {file.path.split('/').pop()}
        <br />
        <b>{percentOf(file.completed, file.length)}%</b> · {humanizeSize(file.completed) || `0 ${t('B')}`} /{' '}
        {humanizeSize(file.length)}
      </div>
      {file.completed > 0 && (
        <Button size='small' variant='outlined' color='primary' disabled={busy} onClick={() => remove(file)}>
          {t('DeleteFromDisk')}
        </Button>
      )}
    </div>
  ))
}

export default function OnDisk({ isOffline, isLoading }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [data, setData] = useState(null)
  const [expanded, setExpanded] = useState(null)
  const [busy, setBusy] = useState(false)
  const closeDialog = () => {
    setOpen(false)
    setExpanded(null)
  }

  const ref = useOnStandaloneAppOutsideClick(closeDialog)

  const refresh = useCallback(
    () =>
      axios
        .get(onDiskHost())
        .then(res => setData(res.data))
        .catch(() => {}),
    [],
  )

  useEffect(() => {
    if (!open) return undefined
    refresh()
    const id = setInterval(refresh, 5000)
    return () => clearInterval(id)
  }, [open, refresh])

  const remove = ({ hash, title }) => {
    // eslint-disable-next-line no-alert
    if (!window.confirm(`${t('DeleteTorrentFilesConfirm')}\n${title}`)) return
    setBusy(true)
    setExpanded(null)
    deleteFromDisk(hash)
      // eslint-disable-next-line no-alert
      .catch(() => window.alert(t('DeleteFailed')))
      .finally(() => {
        setBusy(false)
        refresh()
      })
  }

  const items = data?.items || []
  const used = items.reduce((sum, item) => sum + item.on_disk, 0)

  return (
    <>
      <StyledMenuButtonWrapper disabled={isOffline || isLoading} button onClick={() => setOpen(true)}>
        {isStandaloneApp ? (
          <>
            <StorageIcon />
            <div>{t('OnDisk')}</div>
          </>
        ) : (
          <>
            <ListItemIcon>
              <StorageIcon />
            </ListItemIcon>

            <ListItemText primary={t('OnDisk')} />
          </>
        )}
      </StyledMenuButtonWrapper>

      <StyledDialog open={open} onClose={closeDialog} ref={ref} fullWidth maxWidth='md'>
        <DialogTitle>{t('OnDisk')}</DialogTitle>
        <DialogContent>
          {!data && <LinearProgress color='secondary' />}
          {data && (
            <p>
              {t('UsedOnDisk')}: <b>{humanizeSize(used) || `0 ${t('B')}`}</b>
              {data.disk_free !== undefined && (
                <>
                  {' '}
                  · {t('DiskFree')}: <b>{humanizeSize(data.disk_free)}</b>
                </>
              )}
            </p>
          )}
          {items.map(item => {
            const percent = percentOf(item.on_disk, item.size)
            return (
              <div key={item.hash} style={{ borderTop: '1px solid rgba(128,128,128,0.3)', padding: '10px 0' }}>
                <div style={rowStyle}>
                  <div style={{ flex: 1, wordBreak: 'break-word' }}>
                    {item.title}
                    <br />
                    <b>{item.size > 0 ? `${percent}% · ` : ''}</b>
                    {humanizeSize(item.on_disk)}
                    {item.size > 0 && ` / ${humanizeSize(item.size)}`}
                    {item.pinned && ` · ${t('KeepFilesOn')}`}
                    <LinearProgress variant='determinate' value={percent} color='secondary' />
                  </div>
                  <Button
                    size='small'
                    variant='outlined'
                    color='primary'
                    onClick={() => setExpanded(expanded === item.hash ? null : item.hash)}
                  >
                    {t('Files')}
                  </Button>
                  <Button
                    size='small'
                    variant='contained'
                    color='secondary'
                    disabled={busy}
                    onClick={() => remove(item)}
                  >
                    {t('DeleteFromDisk')}
                  </Button>
                </div>
                {expanded === item.hash && <Files hash={item.hash} onChanged={refresh} />}
              </div>
            )
          })}
        </DialogContent>
        <DialogActions>
          <Button variant='outlined' onClick={closeDialog} color='secondary'>
            {t('Close')}
          </Button>
        </DialogActions>
      </StyledDialog>
    </>
  )
}
