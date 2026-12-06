export const weekdays = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]
export const dateLabel = new Intl.DateTimeFormat("en-US", { weekday: "long", month: "long", day: "numeric", year: "numeric" }).format
export const monthLabel = new Intl.DateTimeFormat("en-US", { month: "long", year: "numeric" }).format

// Use local calendar arithmetic so month boundaries also work across DST.
export function monthStart(month: string, offset = 0) {
  const first = new Date(`${month}-01T12:00:00`)
  first.setMonth(first.getMonth() + offset)
  return first
}

export function calendarDates(first: Date) {
  const offset = (first.getDay() + 6) % 7
  const last = new Date(first)
  last.setMonth(last.getMonth() + 1, 0)
  const cellCount = Math.ceil((offset + last.getDate()) / 7) * 7
  return Array.from({ length: cellCount }, (_, index) => {
    const date = new Date(first)
    date.setDate(1 - offset + index)
    return date
  })
}
