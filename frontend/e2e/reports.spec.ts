import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'
import type { SiteModel } from '../src/api/types'
import { mockServer } from './mock'
import { reportOf } from './report'
import { shoot } from './shoot'

// Reports page (spec 11, 12) for R4, light and dark, and axe.
const site = {
  ...(JSON.parse(
    readFileSync(new URL('../../internal/app/testdata/site-r4.json', import.meta.url), 'utf8'),
  ) as SiteModel),
  data_since: '2025-03-01',
}

for (const scheme of ['light', 'dark'] as const) {
  test(`reports ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site)
    await page.goto('/reports?from=2026-10-01&to=2026-10-31&compare=last_year')
    await expect(page.getByText('414,2 kWh').first()).toBeVisible()
    await expect(page.getByText('+8,9 %')).toBeVisible()
    await expect(page.getByText('vorher 380,5 kWh')).toBeVisible()
    await shoot(page, `reports-${scheme}.png`)
  })
}

test('report controls and downloads', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/reports?from=2026-10-01&to=2026-10-31&compare=last_year')
  const phone = test.info().project.name === 'phone'
  // Phones keep period and comparison in one sheet, the downloads in another.
  const period = async () => {
    if (phone) await page.locator('button[aria-haspopup="dialog"]:has-text("Letzt")').click()
  }
  const done = async () => {
    if (phone) await page.getByRole('button', { name: 'Fertig' }).click()
  }
  await period()
  if (phone) await page.getByRole('button', { name: 'Letztes Jahr' }).click()
  else {
    await page.getByRole('button', { name: /^Vorlage:/ }).click()
    await page.getByRole('option', { name: 'Letztes Jahr' }).click()
  }
  await expect(page).toHaveURL(/from=2025-01-01&to=2025-12-31/)
  // The themed select: opens a listbox, keyboard and pointer both choose.
  await page.getByRole('button', { name: 'Vergleich: Vorjahr' }).click()
  const list = page.getByRole('listbox', { name: 'Vergleich' })
  await expect(list.getByRole('option', { name: 'Vorjahr' })).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('Escape')
  await expect(list).toHaveCount(0)
  await page.getByRole('button', { name: 'Vergleich: Vorjahr' }).press('ArrowDown')
  await page.keyboard.press('End')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/compare=none/)
  await expect(page.getByText(/^Verglichen mit/)).toHaveCount(0)
  if (phone) await expect(page.getByText(/· verglichen mit/)).toHaveCount(0)
  await done()
  // The period table is folded until asked for.
  const table = page.getByRole('button', { name: /^Tabelle/ })
  await expect(table).toHaveAttribute('aria-expanded', 'false')
  await table.click()
  await expect(page.getByRole('region', { name: 'Tabelle' })).toBeVisible()
  // Dates come from the themed calendar.
  await period()
  await page.getByRole('button', { name: /^Zeitraum:/ }).click()
  const range = page.getByRole('dialog', { name: 'Zeitraum' })
  for (let i = 0; i < 10; i++) await range.getByRole('button', { name: 'Vorheriger Monat' }).click()
  await range.getByRole('button', { name: 'Montag, 3. Februar 2025' }).click()
  await range.getByRole('button', { name: 'Freitag, 7. Februar 2025' }).click()
  await expect(page).toHaveURL(/from=2025-02-03&to=2025-02-07/)
  await done()
  if (phone) await page.getByRole('button', { name: 'Exportieren' }).click()
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'CSV' }).click()
  expect((await download).suggestedFilename()).toBe('pvmon-report-2026-10-01_2026-10-31.csv')
  await page.getByRole('button', { name: 'PDF' }).click()
  await expect(page.getByRole('alert')).toHaveText('Interner Serverfehler.')
})

test('a comparison without a common day is one note, not empty tiles', async ({ page }) => {
  await mockServer(page, site)
  await page.route('**/api/v1/report?**', (r) => {
    const report = reportOf(new URL(r.request().url()))
    return r.fulfill({ json: { ...report, comparison: { ...report.comparison!, matched_days: 0 } } })
  })
  await page.goto('/reports?from=2026-10-01&to=2026-10-31&compare=last_year')
  await expect(page.getByText(/^Keine Daten für den Vergleichszeitraum/)).toBeVisible()
  await expect(page.getByText(/^vorher /)).toHaveCount(0)
})

test('a picked comparison is remembered', async ({ page }) => {
  await mockServer(page, site)
  await page.route('**/api/v1/report?**', (r) =>
    r.fulfill({ json: reportOf(new URL(r.request().url())) }),
  )
  await page.goto('/reports')
  const select = page.getByRole('button', { name: /^Vergleich:/ })
  const open = async () => {
    if (test.info().project.name !== 'phone') return
    await page.locator('button[aria-haspopup="dialog"]:has-text("Letzt")').click()
  }
  await open()
  await expect(select).toHaveAccessibleName('Vergleich: Kein Vergleich')
  await select.click()
  await page.getByRole('option', { name: 'Vorjahr' }).click()
  await expect(page).toHaveURL(/compare=last_year/)
  await page.goto('/reports')
  await open()
  await expect(select).toHaveAccessibleName('Vergleich: Vorjahr')
})

test('an empty report says from when there is data', async ({ page }) => {
  await mockServer(page, site)
  await page.route('**/api/v1/report?**', (r) => {
    const report = reportOf(new URL(r.request().url()))
    const total = { ...report.summary.total, pv_kwh: null, consumption_kwh: null }
    return r.fulfill({ json: { ...report, summary: { ...report.summary, total } } })
  })
  const note = page.getByText('Keine Daten in diesem Zeitraum. Daten gibt es ab 01.03.2025.')
  await page.goto('/reports?from=2025-01-01&to=2025-01-31')
  await expect(note).toBeVisible()
  // A period that reaches into the data gets no note.
  await page.goto('/reports?from=2025-02-01&to=2025-03-31')
  await expect(page.getByRole('button', { name: /^Tabelle/ })).toBeVisible()
  await expect(note).toHaveCount(0)
})
