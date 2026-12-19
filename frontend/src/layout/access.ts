interface Route {
  meta: Record<PropertyKey, unknown>
  query?: Record<string, unknown>
}

/** An admin page, unless it is opened without an area or at its open one. */
export function needsAdmin(to: Route): boolean {
  const area = to.query?.section
  return to.meta.admin === true && !(to.meta.open && (area === undefined || area === to.meta.open))
}
