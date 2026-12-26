import axios from 'axios'
import { useCallback, useEffect, useRef, useState } from 'react'
import { downloadsHost, streamHost } from 'utils/Hosts'

// Polls the per-file download state of a torrent while its dialog is open
export default function useDownloads(hash) {
  const [data, setData] = useState({ downloads: {}, speed: 0 })
  const isMounted = useRef(true)

  const refresh = useCallback(
    () =>
      axios
        .get(downloadsHost(), { params: { hash } })
        .then(({ data: { files, speed } }) => {
          if (isMounted.current) setData({ downloads: Object.fromEntries(files.map(f => [f.id, f])), speed })
        })
        .catch(() => {}),
    [hash],
  )

  useEffect(() => {
    isMounted.current = true
    refresh()
    const id = setInterval(refresh, 2000)
    return () => {
      isMounted.current = false
      clearInterval(id)
    }
  }, [refresh])

  const later = () => setTimeout(refresh, 500)

  return {
    ...data,
    startDownload: fileId =>
      axios.get(streamHost(), { params: { link: hash, index: fileId, download: '' } }).then(later),
    stopDownload: fileId => axios.post(`${downloadsHost()}/stop`, { hash, index: fileId }).then(later),
  }
}
