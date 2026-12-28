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
  await expect(page.getByRole('heading', { name: /Meldungen am/ })).toBeVisible()
  await expect(page.getByText('Netzüberspannung')).toBeVisible()
  await expect(page.getByText('Wartend')).toHaveCount(0)
  // Hiding a register removes its row and its messages.
  await page.getByRole('button', { name: 'Netzfehler', exact: true }).click()
  await expect(page.getByText('Netzüberspannung')).toHaveCount(0)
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
})

test('a day names the warning that began before it', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/devices/wr1?day=2026-11-15#status')
  await expect(page.getByText('seit 12.11.2026, 03:00')).toBeVisible()
  await expect(page.getByText('Keine Änderungen an diesem Tag.')).toHaveCount(0)
})
