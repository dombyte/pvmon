import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'
import type { SiteModel } from '../src/api/types'
import { mockServer } from './mock'
import { shoot } from './shoot'

// Devices and device detail (spec 11.3) for R4, light and dark, and axe.
const site = {
  ...(JSON.parse(
    readFileSync(new URL('../../internal/app/testdata/site-r4.json', import.meta.url), 'utf8'),
  ) as SiteModel),
  data_since: '2025-03-01',
}

for (const scheme of ['light', 'dark'] as const) {
  test(`devices ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site)
    await page.goto('/devices')
    await expect(page.getByRole('link', { name: /^wr1/ })).toBeVisible()
    await expect(page.getByRole('link', { name: /^warp.*Offline/ })).toBeVisible()
    await expect(page.getByRole('link', { name: /5\. Nov\.: Störung/ }).first()).toBeVisible()
    await shoot(page, `devices-${scheme}.png`)
  })

  test(`device detail ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site)
    await page.goto('/devices/wr1')
    await expect(page.getByRole('heading', { name: 'wr1', level: 1 })).toBeVisible()
    await expect(page.getByText('Netzüberspannung')).toBeVisible()
    await expect(page.getByText('2,4 kW').first()).toBeVisible()
    await shoot(page, `device-${scheme}.png`)
  })

}

test('device list links to the detail', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/devices')
  await page.getByRole('link', { name: /^wr1/ }).click()
  await expect(page).toHaveURL(/\/devices\/wr1$/)
  await page.goto('/devices/nope')
  await expect(page.getByText('Nicht gefunden.')).toBeVisible()
})

test('a status day opens the device with that day\'s messages', async ({ page }) => {
  await mockServer(page, site)
  // The former status page leads to the device list.
  await page.goto('/status')
  await expect(page).toHaveURL(/\/devices$/)
  await page.getByRole('link', { name: /5\. Nov\.: Störung/ }).first().click()
  await expect(page).toHaveURL(/\/devices\/wr1\?day=2026-11-05#status$/)
  await expect(page.getByRole('button', { name: 'Alle Meldungen' })).toContainText('5. Nov.')
  await expect(page.getByText('Netzüberspannung')).toBeVisible()
  await expect(page.getByText('Wartend')).toHaveCount(0)
  // Choosing a register shows only that one; "All" shows every one again.
  const verbindung = page.getByRole('button', { name: 'Verbindung', exact: true })
  await verbindung.click()
  await expect(page.getByText('Netzüberspannung')).toHaveCount(0)
  await page.getByRole('button', { name: 'Alle', exact: true }).click()
  await expect(page.getByText('Netzüberspannung')).toBeVisible()
  await page.getByRole('button', { name: 'Alle Meldungen' }).click()
  await expect(page).toHaveURL(/\/devices\/wr1#status$/)
})

test('status bars tell how long each state lasted', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'hover needs a pointer')
  await mockServer(page, site)
  await page.goto('/devices')
  const bar = page.getByRole('link', { name: /^5\. Nov\.: Störung \(/ }).first()
  await expect(bar).toHaveAccessibleName(/Störung \d/)
  await bar.hover()
  await expect(page.getByText('Do., 5. Nov.')).toBeVisible()
  await page.mouse.move(0, 0)
  await expect(page.getByText('Do., 5. Nov.')).toHaveCount(0)
})

test('a failed poll shows in the list, the interval on the detail page', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/devices')
  await expect(page.getByText('fehlgeschlagen nach 2.003 ms')).toBeVisible()
  await page.goto('/devices/wr1')
  await expect(page.getByText(/Abfrage: alle 5 s/)).toBeVisible()
  await expect(page.getByText('312 ms')).toBeVisible()
  // Other values than power, charge and energy wait behind "Details".
  await expect(page.getByText('356,2')).toHaveCount(0)
  await page.getByRole('button', { name: 'Details', exact: true }).click()
  await expect(page.getByText('356,2')).toBeVisible()
  await expect(page.getByText('5,1 kWh rein · 3,2 kWh raus')).toBeVisible()
  await expect(page.getByText('64 %')).toBeVisible()
  await page.goto('/devices/warp')
  await expect(page.getByText('lädt', { exact: true })).toBeVisible()
})

test('a day names the warning that began before it', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/devices/wr1?day=2026-11-15#status')
  await expect(page.getByText('seit 12.11.2026, 03:00')).toBeVisible()
  await expect(page.getByText('Keine Änderungen an diesem Tag.')).toHaveCount(0)
})

test('a long message list renders in steps and says when it is cut', async ({ page }) => {
  await mockServer(page, site)
  const events = Array.from({ length: 250 }, (_, i) => ({
    register: 'operating',
    at: new Date(Date.parse('2026-11-19T12:00:00+01:00') - i * 3_600_000).toISOString(),
    code: 3,
    level: 'ok',
    texts: [{ de: 'Netzbetrieb', en: 'Generating' }],
  }))
  await page.route(
    (u) => u.pathname === '/api/v1/devices/wr1/status',
    (r) => r.fulfill({ contentType: 'application/json', body: JSON.stringify({ events, truncated: true }) }),
  )
  await page.goto('/devices/wr1')
  const rows = page.getByRole('region', { name: 'Meldungen' }).getByRole('listitem')
  await expect(page.getByText('Änderungen: 250')).toBeVisible()
  await expect(page.getByText('Nur die neuesten 5.000')).toBeVisible()
  await expect(rows).toHaveCount(200)
  await page.getByRole('button', { name: 'Ältere anzeigen' }).click()
  await expect(rows).toHaveCount(250)
  await expect(page.getByRole('region', { name: 'Meldungen' })).toBeFocused()
  // A cut list does not claim that a register has no changes, and a day offers no shorter time.
  await page.getByRole('button', { name: 'Verbindung', exact: true }).click()
  await expect(page.getByText('Keine Änderungen in diesem Zeitraum.')).toHaveCount(0)
  await expect(page.getByText('Wähle einen kürzeren Zeitraum.')).toBeVisible()
  await page.goto('/devices/wr1?day=2026-11-19')
  await expect(page.getByText('Nur die neuesten 5.000')).toBeVisible()
  await expect(page.getByText('Wähle einen kürzeren Zeitraum.')).toHaveCount(0)
})
