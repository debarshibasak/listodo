import { useEffect, useRef, useState } from "react"
import { CalendarDays, ExternalLink, Loader2, RefreshCw } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { request } from "@/lib/api"
import { usePageVisible } from "@/lib/use-page-visible"

type CalendarStatus = {
  configured: boolean
  connected: boolean
  authorizeUrl?: string
  syncing: boolean
  lastSync?: string
  count: number
  error?: string
}

export function GoogleCalendarIntegration() {
  const [status, setStatus] = useState<CalendarStatus>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const file = useRef<HTMLInputElement>(null)
  const visible = usePageVisible()
  const polling = status?.authorizeUrl || status?.syncing ? 1500 : 15000

  useEffect(() => {
    if (!visible || busy) return
    let active = true
    let timer: ReturnType<typeof setTimeout>
    async function refresh() {
      try {
        const next = await request<CalendarStatus>("google-calendar")
        if (active) setStatus(next)
      } catch (e) {
        if (active) setError(e instanceof Error ? e.message : String(e))
      } finally {
        if (active) timer = setTimeout(refresh, polling)
      }
    }
    void refresh()
    return () => { active = false; clearTimeout(timer) }
  }, [visible, busy, polling])

  async function action(name: string, body: unknown = {}) {
    setBusy(true)
    setError("")
    try {
      setStatus(await request<CalendarStatus>(`google-calendar/${name}`, body))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  async function importClient(selected: File) {
    try {
      if (selected.size > 64 * 1024) throw new Error()
      const credentials = JSON.parse(await selected.text())
      if (!credentials?.installed?.client_id || !credentials.installed.client_secret) throw new Error()
      await action("connect", { installed: {
        client_id: credentials.installed.client_id,
        client_secret: credentials.installed.client_secret,
      } })
    } catch {
      setError("Choose the JSON file downloaded for a Google Desktop app OAuth client.")
    }
  }

  return (
    <Card>
      <CardContent className="pb-5">
        <div className="settings-section-heading">
          <CalendarDays aria-hidden="true" />
          <div>
            <h2>Google Calendar</h2>
            <p>Show open tasks with due dates as all-day events on your primary Google calendar.</p>
          </div>
        </div>
        <input ref={file} type="file" accept=".json,application/json" aria-label="Desktop OAuth client JSON" hidden
          onChange={e => {
            const selected = e.currentTarget.files?.[0]
            e.currentTarget.value = ""
            if (selected) void importClient(selected)
          }}
        />
        {status?.connected ? (
          <>
            <p className="calendar-sync-detail" role="status">
              {status.syncing ? "Syncing with Google Calendar…" : status.lastSync
                ? `${status.count} scheduled ${status.count === 1 ? "task" : "tasks"} · Last synced ${new Date(status.lastSync).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" })}`
                : "Connected to Google Calendar"}
            </p>
            <div className="calendar-sync-actions">
              <Button type="button" size="sm" variant="outline" disabled={busy || status.syncing} onClick={() => void action("sync")}>
                <RefreshCw className={status.syncing ? "animate-spin" : ""} />Sync now
              </Button>
              <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => void action("disconnect")}>Disconnect</Button>
            </div>
            <p className="calendar-sync-detail">Sync runs every minute while Listodo is open. Disconnecting leaves existing events in Google Calendar.</p>
          </>
        ) : status?.authorizeUrl ? (
          <>
            <p className="calendar-sync-detail">Choose the Google account to sync with and approve calendar access in your browser.</p>
            <div className="calendar-sync-actions">
              <Button asChild size="sm"><a href={status.authorizeUrl} target="_blank" rel="noreferrer">Continue with Google<ExternalLink /></a></Button>
              <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => void action("disconnect")}>Cancel</Button>
            </div>
          </>
        ) : status ? (
          <>
            <p className="calendar-sync-detail">
              {status.configured ? "Connect a Google account to start syncing." : <>For first-time setup, enable the Google Calendar API and download a Desktop app OAuth client JSON from Google Cloud. <a href="https://developers.google.com/workspace/calendar/api/quickstart/go#set_up_your_environment" target="_blank" rel="noreferrer">Setup guide</a></>}
            </p>
            <div className="calendar-sync-actions">
              <Button type="button" size="sm" variant="outline" disabled={busy}
                onClick={() => status.configured ? void action("connect") : file.current?.click()}>
                {busy && <Loader2 className="animate-spin" />}{status.configured ? "Connect Google Calendar" : "Choose OAuth client JSON"}
              </Button>
              {status.configured && <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => file.current?.click()}>Change OAuth client</Button>}
            </div>
          </>
        ) : <p className="calendar-sync-detail" role="status">Checking connection…</p>}
        {(error || status?.error) && <p className="mt-3 text-destructive text-xs" role="alert">{error || status?.error}</p>}
      </CardContent>
    </Card>
  )
}
