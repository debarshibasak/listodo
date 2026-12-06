import { useCallback, useEffect, useLayoutEffect, useRef, useState, type CSSProperties, type DragEvent } from "react"
import { CalendarDays, ChevronDown, ChevronLeft, ChevronRight, Circle, CircleCheck, CircleDashed, GripVertical, Loader2, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { day, type Task } from "@/lib/api"
import { calendarDates, dateLabel, monthLabel, monthStart, weekdays } from "@/lib/calendar"
import { cn } from "@/lib/utils"

const taskDragType = "application/x-listodo-calendar-task"
const dragScrollEdge = 56

type CalendarView = { selectedDate: string; months: string[] }
type CalendarPosition = { month: string; focus?: boolean } | { date: string } | { anchor: HTMLElement; offset: number }

export function calendarForDate(date: string): CalendarView {
  return { selectedDate: date, months: [date.slice(0, 7)] }
}

export function TaskCalendar({ tasks, view, onViewChange, selectedIds, onSelect, onCreate, onEdit, onSchedule }: {
  tasks: Task[]
  view: CalendarView
  onViewChange: (view: CalendarView) => void
  selectedIds: string[]
  onSelect: (ids: string[]) => void
  onCreate: (date: string) => void
  onEdit: (task: Task) => void
  onSchedule: (taskIds: string[], dueDate: string) => Promise<void>
}) {
  const [dragged, setDragged] = useState<{ id: string; ids: string[]; dueDate: string; originMonth?: string } | null>(null)
  const selection = new Set(selectedIds)
  const dragging = new Set(dragged?.ids)
  const [dropDate, setDropDate] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [message, setMessage] = useState("")
  const [error, setError] = useState("")
  const monthColumn = useRef<HTMLDivElement>(null)
  const lastScrollTop = useRef(0)
  const dragPointer = useRef<{ x: number; y: number } | null>(null)
  const { selectedDate, months } = view
  const pendingPosition = useRef<CalendarPosition | null>({ month: selectedDate.slice(0, 7) })
  const nextMonth = monthStart(months[months.length - 1], 1)
  const nextMonthKey = day(nextMonth).slice(0, 7)
  const today = day()
  const unscheduled = tasks.filter(task => !task.dueDate && task.status !== "done")
  const byDate = new Map<string, Task[]>()
  const monthCounts = new Map<string, number>()
  for (const task of tasks) {
    if (task.dueDate) {
      const month = task.dueDate.slice(0, 7)
      monthCounts.set(month, (monthCounts.get(month) || 0) + 1)
      const tasksOnDay = byDate.get(task.dueDate)
      if (tasksOnDay) tasksOnDay.push(task)
      else byDate.set(task.dueDate, [task])
    }
  }

  const endDrag = useCallback(() => {
    dragPointer.current = null
    setDragged(null)
    setDropDate(null)
  }, [])

  const appendMonth = useCallback(() => {
    onViewChange({ selectedDate, months: [...months, nextMonthKey] })
  }, [onViewChange, selectedDate, months, nextMonthKey])

  useLayoutEffect(() => {
    const pane = monthColumn.current
    const position = pendingPosition.current
    if (!pane || !position) return
    pendingPosition.current = null
    if ("anchor" in position) {
      pane.scrollTop += position.anchor.offsetTop - position.offset
    } else {
      const target = "date" in position
        ? pane.querySelector<HTMLElement>(`[data-date="${position.date}"] .calendar-date`)
        : pane.querySelector<HTMLElement>(`[data-month="${position.month}"]`)
      if (target) {
        const inset = "date" in position ? (pane.clientHeight - target.offsetHeight) / 2 : 0
        if ("focus" in position && position.focus) target.querySelector("h2")?.focus({ preventScroll: true })
        const top = pane.scrollTop + target.getBoundingClientRect().top - pane.getBoundingClientRect().top - inset
        pane.scrollTop = Math.max((pane.firstElementChild as HTMLElement).offsetTop, top)
      }
    }
    lastScrollTop.current = pane.scrollTop
  }, [months])

  const extendAtEdge = useCallback((direction: number) => {
    const pane = monthColumn.current
    if (!pane || pendingPosition.current) return
    const first = pane.firstElementChild as HTMLElement
    const last = pane.lastElementChild as HTMLElement
    if (direction < 0 && pane.scrollTop <= first.offsetTop) {
      pendingPosition.current = { anchor: first, offset: first.offsetTop }
      const month = day(monthStart(months[0], -1)).slice(0, 7)
      onViewChange({ selectedDate, months: [month, ...months] })
    } else if (direction > 0 && pane.scrollTop + pane.clientHeight >= last.offsetTop + last.offsetHeight) {
      appendMonth()
    }
  }, [appendMonth, months, selectedDate, onViewChange])

  function scrollMonths() {
    const top = monthColumn.current!.scrollTop
    const delta = top - lastScrollTop.current
    lastScrollTop.current = top
    if (!dragged && delta) extendAtEdge(delta)
  }

  useEffect(() => {
    const pane = monthColumn.current
    if (!dragged || !pane) return

    // Native dragover events can be far apart while the pointer is held still.
    const timer = window.setInterval(() => {
      const point = dragPointer.current
      if (!point) return
      const viewport = pane.getBoundingClientRect()
      if (point.x < viewport.left || point.x > viewport.right || point.y < viewport.top || point.y > viewport.bottom) return
      const fromTop = point.y - viewport.top
      const fromBottom = viewport.bottom - point.y
      const distance = Math.min(fromTop, fromBottom)
      if (distance >= dragScrollEdge) return

      const direction = fromTop < fromBottom ? -1 : 1
      extendAtEdge(direction)
      pane.scrollTop += direction * Math.ceil((dragScrollEdge - distance) / 4)
    }, 30)
    document.addEventListener("dragend", endDrag)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener("dragend", endDrag)
    }
  }, [dragged, extendAtEdge, endDrag])

  function changeMonth(amount: number) {
    onSelect([])
    const pane = monthColumn.current!
    const visible = Array.from(pane.querySelectorAll<HTMLElement>("[data-month]")).find(panel => panel.offsetTop + panel.offsetHeight > pane.scrollTop)
    const date = day(monthStart(visible?.dataset.month ?? months[months.length - 1], amount))
    pendingPosition.current = { month: date.slice(0, 7) }
    onViewChange(calendarForDate(date))
  }
  function jumpToCurrent() {
    onSelect([])
    const date = day()
    pendingPosition.current = { date }
    onViewChange(calendarForDate(date))
  }
  function showNextMonth() {
    pendingPosition.current = { month: nextMonthKey, focus: true }
    appendMonth()
  }
  function createOnDate(date: string) {
    onSelect([])
    const month = date.slice(0, 7)
    if (!months.includes(month)) pendingPosition.current = { date }
    onViewChange(months.includes(month) ? { ...view, selectedDate: date } : calendarForDate(date))
    onCreate(date)
  }
  function startDrag(e: DragEvent, task: Task, originMonth?: string) {
    const ids = selection.has(task.id) ? selectedIds : [task.id]
    if (!selection.has(task.id)) onSelect([])
    e.dataTransfer.setData(taskDragType, task.id)
    e.dataTransfer.effectAllowed = "move"
    setDragged({ id: task.id, ids, dueDate: task.dueDate, originMonth })
  }
  function trackDragPointer(e: DragEvent) {
    if (!dragged) return
    dragPointer.current = (e.target as Element).closest(".calendar-unscheduled") ? null : { x: e.clientX, y: e.clientY }
  }
  function dragOver(e: DragEvent, date: string) {
    if (saving || !e.dataTransfer.types.includes(taskDragType)) return
    e.preventDefault()
    e.dataTransfer.dropEffect = "move"
    setDropDate(date)
  }
  async function dropTask(e: DragEvent, date: string) {
    e.preventDefault()
    const id = e.dataTransfer.getData(taskDragType)
    const task = tasks.find(task => task.id === id)
    const ids = dragged?.id === id ? dragged.ids : [id]
    endDrag()
    if (saving || !task || (ids.length === 1 && task.dueDate === date)) return
    setSaving(true)
    setError("")
    setMessage("")
    try {
      await onSchedule(ids, date)
      onSelect([])
      const subject = ids.length === 1 ? `“${task.title}”` : `${ids.length} tasks`
      setMessage(date ? `Scheduled ${subject} for ${dateLabel(new Date(`${date}T12:00:00`))}.` : `Removed the due date from ${subject}.`)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally { setSaving(false) }
  }
  function taskButton(task: Task, month?: string) {
    const Icon = task.status === "done" ? CircleCheck : task.status === "working" ? CircleDashed : Circle
    const selected = selection.has(task.id)
    const toggle = () => onSelect(selected ? selectedIds.filter(id => id !== task.id) : [...selectedIds, task.id])
    return <button key={task.id} type="button"
      className={cn("calendar-task", task.status === "done" && "is-completed", dragging.has(task.id) && "is-dragging")}
      draggable={!saving} onDragStart={e => startDrag(e, task, month)}
      onClick={e => { if (e.shiftKey) toggle(); else { onSelect([]); onEdit(task) } }}
      onKeyDown={e => {
        if (e.shiftKey && (e.key === " " || e.key === "Enter")) { e.preventDefault(); if (!e.repeat) toggle() }
      }}
      aria-pressed={selected} aria-keyshortcuts="Shift+Enter Shift+Space" disabled={saving}
      aria-label={`${month ? "Edit" : "Schedule"} ${task.title}`} title={task.title}>
      {month ? <Icon /> : <GripVertical />}
      <span>{task.title}</span>
      {task.priority >= 2 && <span className="calendar-priority" aria-label={task.priority === 3 ? "Urgent priority" : "High priority"}>{task.priority === 3 ? "!!" : "!"}</span>}
    </button>
  }

  function monthHeading(month: string) {
    return <div className="calendar-month">
      <h2 tabIndex={-1}>{monthLabel(monthStart(month))}</h2>
      <span>{monthCounts.get(month) || 0} scheduled</span>
    </div>
  }
  function monthGrid(month: string) {
    const first = monthStart(month)
    const dates = calendarDates(first)
    return <div className="calendar-month-scroll" tabIndex={0} role="region" aria-label={`${monthLabel(first)} calendar`}>
      <div className="calendar-grid" style={{ "--calendar-weeks": dates.length / 7 } as CSSProperties}>
        {weekdays.map(weekday => <div className="calendar-weekday" key={weekday}>{weekday}</div>)}
        {dates.map(date => {
          const key = day(date)
          const outsideMonth = date.getMonth() !== first.getMonth()
          // Keep the original drag source mounted when its spillover date gains a month panel.
          const ownerMonth = dragged?.dueDate === key && dragged.originMonth ? dragged.originMonth : key.slice(0, 7)
          if (month !== ownerMonth && months.includes(ownerMonth)) {
            return <div key={key} className="calendar-day outside-month" aria-hidden="true" />
          }
          const label = dateLabel(date)
          const dayTasks = byDate.get(key) || []
          return <div key={key} data-date={key} role="group" aria-label={label}
            className={cn("calendar-day", outsideMonth && "outside-month", key === today && "is-today", key === selectedDate && "is-selected", dropDate === key && "is-drop-target")}
            onDragEnter={e => dragOver(e, key)} onDragOver={e => dragOver(e, key)}
            onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDropDate(null) }} onDrop={e => void dropTask(e, key)}>
            <button type="button" className="calendar-add-day" aria-label={`Add task for ${label}`} disabled={saving}
              onClick={() => createOnDate(key)}><Plus /></button>
            <time className="calendar-date" dateTime={key} aria-current={key === today ? "date" : undefined}>{date.getDate()}</time>
            <div className="calendar-day-tasks">{dayTasks.map(task => taskButton(task, month))}</div>
          </div>
        })}
      </div>
    </div>
  }

  return <section className="task-calendar" aria-label="Task calendar" aria-busy={saving}
    onDragEnter={trackDragPointer} onDragOver={trackDragPointer}
    onDragLeave={e => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null)) dragPointer.current = null
    }}>
    <div className="calendar-toolbar">
      {selectedIds.length ? <div className="calendar-selection">
        <span role="status">{selectedIds.length} selected</span>
        <button type="button" onClick={() => onSelect([])}>Clear selection</button>
      </div> : <p className="calendar-hint">Click a date to add a task. Shift-click tasks, then drag them together.</p>}
      <div className="calendar-navigation">
        <Button variant="outline" size="sm" onClick={jumpToCurrent}>Current</Button>
        <Button variant="ghost" size="icon-xs" aria-label="Previous month" onClick={() => changeMonth(-1)}><ChevronLeft /></Button>
        <Button variant="ghost" size="icon-xs" aria-label="Next month" onClick={() => changeMonth(1)}><ChevronRight /></Button>
      </div>
    </div>
    <div className="calendar-planner">
      <aside className={cn("calendar-unscheduled", dropDate === "" && "is-drop-target")}
        aria-label="Unscheduled tasks" onDragEnter={e => dragOver(e, "")} onDragOver={e => dragOver(e, "")}
        onDragLeave={() => setDropDate(null)} onDrop={e => void dropTask(e, "")}>
        <h3><CalendarDays />Unscheduled<span>{unscheduled.length}</span></h3>
        <p>Drag onto a day, or open a task to set its due date.</p>
        <div className="calendar-unscheduled-list">{unscheduled.map(task => taskButton(task))}</div>
        {!unscheduled.length && <div className="calendar-unscheduled-empty"><CircleCheck /><span>All clear</span><p>Tasks without a due date appear here.</p></div>}
      </aside>
      <div className="calendar-month-column">
        <div className="calendar-months" ref={monthColumn} onScroll={scrollMonths} tabIndex={0} role="region" aria-label="Calendar months"
          onWheel={e => {
            if (dragged || e.ctrlKey || e.shiftKey || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return
            const pane = e.currentTarget
            // A resize can leave the pane at its limit, where the next wheel gesture won't emit a scroll event.
            if (pane.scrollTop <= 0 || pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 1) extendAtEdge(e.deltaY)
          }}>
          {months.map(month => <div key={month} className="calendar-month-panel" data-month={month}>
            {monthHeading(month)}
            {monthGrid(month)}
          </div>)}
        </div>
        <Button variant="outline" size="sm" className="calendar-show-month" onClick={showNextMonth}>
          <ChevronDown />Show {monthLabel(nextMonth)}
        </Button>
      </div>
    </div>
    <div className="calendar-feedback" role="status">{saving ? <><Loader2 className="animate-spin" />Saving schedule…</> : message}</div>
    {error && <p className="calendar-error" role="alert">{error}</p>}
  </section>
}
