import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'
import type { SiteModel } from '../src/api/types'
import { mockServer } from './mock'
import { shoot } from './shoot'

// History (spec 11.8): 30 days of R4 with one day without data, light and dark, desktop
// and phone (projects), and axe.
const site = {
  ...(JSON.parse(
    readFileSync(new URL('../../internal/app/testdata/site-r4.json', import.meta.url), 'utf8'),
  ) as SiteModel),
  data_since: '2025-03-01',
}

for (const scheme of ['light', 'dark'] as const) {
  test(`history ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site)
    await page.goto('/history')
    await expect(page.getByRole('heading', { name: 'Verlauf', level: 1 })).toBeVisible()
    await expect(page.getByRole('button', { name: /21\. Okt\. – 19\. Nov\. 2026/ })).toBeVisible()
    await expect(page.getByRole('button', { name: /Datenqualität/ })).toBeVisible()
    await expect(page.locator('[role="img"] svg')).toHaveCount(3)

    await shoot(page, `history-${scheme}.png`)
  })
}

test('history switches granularity and range', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/history')
  await page.getByRole('button', { name: /21\. Okt\./ }).click()
  await page.getByRole('button', { name: 'Letzte 7 Tage' }).click()
  await expect(page.getByRole('button', { name: /13\. Nov\. – 19\. Nov\. 2026/ })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Nächster Zeitraum' })).toBeDisabled()
  await page.getByRole('button', { name: 'Vorheriger Zeitraum' }).click()
  await expect(page.getByRole('button', { name: /6\. Nov\. – 12\. Nov\. 2026/ })).toBeVisible()
  await page.getByRole('tab', { name: 'Jahre' }).click()
  await expect(page.getByRole('button', { name: '2022 – 2026' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('tab', { name: 'Jahre' })).toHaveAttribute('aria-selected', 'true')
})

test('history takes a custom range from the calendar', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/history')
  await page.getByRole('button', { name: /21\. Okt\./ }).click()
  await page.getByRole('button', { name: /^Benutzerdefiniert:/ }).click()
  const range = page.getByRole('dialog', { name: 'Benutzerdefiniert' })
  await range.getByRole('button', { name: 'Vorheriger Monat' }).click()
  await expect(range.getByText('Oktober 2026')).toBeVisible()
  // Either end may come first.
  await range.getByRole('button', { name: 'Samstag, 10. Oktober 2026' }).click()
  await expect(range.getByText('Ende wählen')).toBeVisible()
  await range.getByRole('button', { name: 'Donnerstag, 1. Oktober 2026' }).click()
  await expect(page.getByRole('button', { name: /1\. Okt\. – 10\. Okt\. 2026/ })).toBeVisible()
})

test('months and years are picked as months and years', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/history')
  await page.getByRole('tab', { name: 'Monate' }).click()
  await page.getByRole('button', { name: /Nov\. 2026/ }).first().click()
  await page.getByRole('button', { name: /^Benutzerdefiniert:/ }).click()
  const range = page.getByRole('dialog', { name: 'Benutzerdefiniert' })
  await expect(range.getByRole('group').getByRole('button')).toHaveCount(12)
  await expect(range.getByRole('button', { name: /Donnerstag/ })).toHaveCount(0)
  if (await range.getByRole('button', { name: 'Juni 2026' }).isVisible()) {
    await range.getByRole('button', { name: 'Vorheriges Jahr' }).click()
  }
  await expect(range.getByRole('button', { name: 'Februar 2025' })).toBeDisabled() // no data yet
  await range.getByRole('button', { name: 'Juni 2025' }).click()
  await range.getByRole('button', { name: 'Nächstes Jahr' }).click()
  await range.getByRole('button', { name: 'November 2026' }).click()
  await expect(page.getByRole('button', { name: /Juni 2025 – Nov\. 2026|Jun\. 2025 – Nov\. 2026/ })).toBeVisible()

  await page.getByRole('tab', { name: 'Jahre' }).click()
  await page.getByRole('button', { name: /2026/ }).first().click()
  await page.getByRole('button', { name: /^Benutzerdefiniert:/ }).click()
  const years = page.getByRole('dialog', { name: 'Benutzerdefiniert' })
  await expect(years.getByRole('button', { name: '2025', exact: true })).toBeEnabled()
  await expect(years.getByRole('button', { name: '2024', exact: true })).toBeDisabled()
  await expect(years.getByRole('button', { name: '2027', exact: true })).toBeDisabled()
  await expect(years.getByText('2016 – 2027')).toBeVisible()
})

test('a long range opens at the newest day, and a picked day can be cleared', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/history')
  await page.getByRole('button', { name: /21\. Okt\./ }).click()
  await page.getByRole('button', { name: 'Letzte 90 Tage' }).click()
  const scroller = page.getByLabel('Diagramm, seitlich scrollbar')
  await expect
    .poll(() => scroller.evaluate((e) => e.scrollWidth - e.clientWidth - e.scrollLeft))
    .toBeLessThan(2)

  const chart = scroller.locator('[role="img"]').first()
  await chart.scrollIntoViewIfNeeded()
  const box = (await chart.boundingBox())!
  const view = (await scroller.boundingBox())!
  const bar = () => page.mouse.click(view.x + view.width / 2, box.y + box.height / 2)
  const clear = page.getByRole('button', { name: 'Auswahl aufheben' })
  await expect(page.getByText('Neuester Tag')).toBeVisible()
  await bar()
  await expect(clear).toBeVisible()
  await bar()
  await expect(clear).toBeHidden()
  await bar()
  await page.keyboard.press('Escape')
  await expect(clear).toBeHidden()
  await bar()
  await clear.click()
  await expect(page.getByText('Neuester Tag')).toBeVisible()
})

test('a tap on a bar shows its tooltip, a second one closes it', async ({ page, isMobile }) => {
  test.skip(!isMobile, 'a mouse that stays over the bar keeps the tooltip')
  await mockServer(page, site)
  await page.goto('/history')
  // A period without data has no tooltip: wait for the figures of the newest day.
  await expect(page.getByText('Neuester Tag')).toBeVisible()
  await expect(page.locator('[aria-live="polite"]')).toContainText('kWh')
  const charts = page.locator('[role="img"]')
  await expect(charts.locator('svg')).toHaveCount(3)
  // The body of a chart tooltip (charts/tooltip.ts).
  const tooltip = page.locator('.min-w-44:visible')
  // The bars redraw on a pick, the ratio lines below them do not: both must open and close.
  for (const chart of [charts.first(), charts.last()]) {
    // A chart that is partly under the bottom bar keeps its tooltip hidden.
    await chart.evaluate((e) => e.scrollIntoView({ block: 'center', inline: 'nearest' }))
    const box = (await chart.boundingBox())!
    const view = (await page.getByLabel('Diagramm, seitlich scrollbar').boundingBox())!
    const tap = () => page.touchscreen.tap(view.x + view.width / 2, box.y + box.height / 2)
    await tap()
    await expect(tooltip).not.toHaveCount(0)
    await tap()
    await expect(tooltip).toHaveCount(0)
  }
})

test('Escape on the range picker keeps the picked day', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/history')
  await expect(page.locator('[aria-live="polite"]')).toContainText('kWh')
  const chart = page.locator('[role="img"]').first()
  await expect(chart.locator('svg')).toBeVisible()
  await chart.scrollIntoViewIfNeeded()
  const box = (await chart.boundingBox())!
  const view = (await page.getByLabel('Diagramm, seitlich scrollbar').boundingBox())!
  await page.mouse.click(view.x + view.width / 2, box.y + box.height / 2)
  const clear = page.getByRole('button', { name: 'Auswahl aufheben' })
  await expect(clear).toBeVisible()
  await page.getByRole('button', { name: /21\. Okt\./ }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(clear).toBeVisible()
})
