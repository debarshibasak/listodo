import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react"
import { CalendarDays, Check, ChevronDown, ChevronLeft, ChevronRight, X } from "lucide-react"
import { Popover } from "radix-ui"
import { day } from "@/lib/api"
import { calendarDates, dateLabel, monthLabel, monthStart, weekdays } from "@/lib/calendar"

const shortDate = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", year: "numeric" }).format
const localDate = (value: string) => new Date(`${value}T12:00:00`)
const supportedYear = (date: Date) => date.getFullYear() >= 0 && date.getFullYear() <= 9999

export function DueDatePicker({ value, onChange, disabled }: { value: string; onChange: (value: string) => void; disabled: boolean }) {
  const [open, setOpen] = useState(false)
  const [cursor, setCursor] = useState(value || day())
  const [entry, setEntry] = useState(value)
  const focusDay = useRef(false)
  const activeButton = useRef<HTMLButtonElement>(null)
  const descriptionId = useId()
  const today = day()
  const month = cursor.slice(0, 7)
  const first = monthStart(month)
  const validEntry = /^\d{4}-\d{2}-\d{2}$/.test(entry) && day(localDate(entry)) === entry

  function changeOpen(next: boolean) {
    if (next) { setCursor(value || day()); setEntry(value) }
    setOpen(next)
  }
  function choose(date: string) {
    onChange(date)
    setOpen(false)
  }
  function adjacentMonth(offset: number) {
    const lastDay = monthStart(month, offset + 1)
    lastDay.setDate(0)
    const next = monthStart(month, offset)
    next.setDate(Math.min(localDate(cursor).getDate(), lastDay.getDate()))
    return next
  }
  function moveFocus(e: KeyboardEvent<HTMLButtonElement>) {
    let next = localDate(cursor)
    const weekday = (next.getDay() + 6) % 7
    const offsets: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7, Home: -weekday, End: 6 - weekday }
    if (e.key in offsets) next.setDate(next.getDate() + offsets[e.key])
    else if (e.key === "PageUp" || e.key === "PageDown") next = adjacentMonth(e.key === "PageUp" ? -1 : 1)
    else return
    e.preventDefault()
    if (supportedYear(next) && day(next) !== cursor) { focusDay.current = true; setCursor(day(next)) }
  }
  useLayoutEffect(() => {
    if (focusDay.current) { activeButton.current?.focus(); focusDay.current = false }
  }, [cursor])

  return <div className="task-editor-schedule">
    <CalendarDays /><span>Due date</span>
    <Popover.Root open={open} onOpenChange={changeOpen}>
      <Popover.Trigger asChild>
        <button type="button" className="due-date-trigger" aria-label="Due date" aria-describedby={descriptionId} disabled={disabled}>
          <span id={descriptionId}>{value ? shortDate(localDate(value)) : "Set date"}</span><ChevronDown />
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content className="due-date-popover" aria-label="Choose due date" align="start" sideOffset={6} collisionPadding={10}
          onOpenAutoFocus={e => { e.preventDefault(); activeButton.current?.focus({ preventScroll: true }) }}>
          <div className="due-date-heading">
            <strong aria-live="polite">{monthLabel(first)}</strong>
            <button type="button" aria-label="Previous month" disabled={month === "0000-01"} onClick={() => setCursor(day(adjacentMonth(-1)))}><ChevronLeft /></button>
            <button type="button" aria-label="Next month" disabled={month === "9999-12"} onClick={() => setCursor(day(adjacentMonth(1)))}><ChevronRight /></button>
          </div>
          <div className="due-date-grid" role="group" aria-label={monthLabel(first)}>
            {weekdays.map(label => <span key={label} aria-hidden="true">{label}</span>)}
            {calendarDates(first).map(date => {
              const key = day(date)
              return <button type="button" key={key} aria-label={dateLabel(date)} aria-pressed={key === value} disabled={!supportedYear(date)}
                aria-current={key === today ? "date" : undefined} data-outside={date.getMonth() !== first.getMonth() || undefined}
                ref={key === cursor ? activeButton : undefined} tabIndex={key === cursor ? 0 : -1}
                onKeyDown={moveFocus} onClick={() => choose(key)}>{date.getDate()}</button>
            })}
          </div>
          <div className="due-date-shortcuts">
            <button type="button" onClick={() => choose(today)}>Today</button>
            <button type="button" onClick={() => { const date = localDate(today); date.setDate(date.getDate() + 1); choose(day(date)) }}>Tomorrow</button>
          </div>
          <div className="due-date-entry">
            <input aria-label="Enter due date" placeholder="YYYY-MM-DD" value={entry} maxLength={10} aria-invalid={entry.length === 10 && !validEntry}
              onChange={e => setEntry(e.target.value)}
              onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); if (validEntry) choose(entry) } }} />
            <button type="button" aria-label="Apply date" disabled={!validEntry} onClick={() => choose(entry)}><Check /></button>
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
    {value && <button type="button" className="due-date-clear" aria-label="Remove due date" title="Remove due date" disabled={disabled} onClick={() => onChange("")}><X /></button>}
  </div>
}
