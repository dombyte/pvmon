import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import type { Me, SiteModel } from '../src/api/types'
import { mockServer } from './mock'
import { shoot } from './shoot'

// The setup wizard (spec 11.14 steps 2–6), light and dark, and axe.
const site = JSON.parse(
  readFileSync(new URL('../../internal/app/testdata/site-r4.json', import.meta.url), 'utf8'),
) as SiteModel
const admin: Me = { user: { id: 1, name: 'admin', via: 'session' }, setup_required: false, public_read: true }

/** The first two steps for the inverter, up to a test read. */
async function addInverter(page: Page, host = '10.0.0.20'): Promise<void> {
  await page.getByRole('button', { name: /solis\/s6-hybrid/ }).click()
  await page.getByRole('button', { name: 'Weiter' }).click()
  await page.getByLabel('Host oder IP-Adresse').fill(host)
  await page.getByRole('button', { name: 'Testen' }).click()
}

for (const scheme of ['light', 'dark'] as const) {
  test(`wizard devices ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site, { me: admin })
    await page.goto('/wizard')
    await addInverter(page)
    await expect(page.getByText('Gelesen in 84 ms.')).toBeVisible()
    await expect(page.getByText('3,2 kW').first()).toBeVisible()
    await shoot(page, `wizard-devices-${scheme}.png`)
  })
}

test('adding a device: meters, check and save', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/wizard')
  await expect(page).toHaveURL(/section=devices&add=1/)
  await addInverter(page)
  await expect(page.getByText('Gelesen in 84 ms.')).toBeVisible()

  await page.getByRole('button', { name: 'Weiter' }).click()
  // The shelly's grid meter stays the grid; the inverter's grid channel is diagnostic.
  const inverter = page.getByRole('region', { name: 's6-hybrid' })
  await expect(inverter.getByRole('button', { name: 'Rolle: Wechselrichter' })).toBeVisible()
  await expect(inverter.getByRole('checkbox', { name: /pv2/ })).not.toBeChecked()
  await expect(inverter.getByRole('checkbox', { name: /pv1/ })).toBeChecked()
  await page.getByLabel('Kapazität (kWh)').fill('10')
  await expect(page.getByRole('button', { name: 'Enthalten in: pv' })).toBeVisible()
  await shoot(page, 'wizard-meters.png')

  await page.getByRole('button', { name: 'Weiter' }).click()
  await expect(page.getByText('Die Bilanz ist plausibel.')).toBeVisible()
  await expect(page.getByText(/= Verbrauch 1,2\skW/)).toBeVisible()
  await expect(page.getByText('pv-pv1').first()).toBeVisible()
  await shoot(page, 'wizard-check.png')

  await page.getByRole('button', { name: 'Konfiguration speichern' }).click()
  await expect(page.getByText('Gespeichert und übernommen.')).toBeVisible()
  // A reload shows the device list, not the add flow again.
  await expect(page).toHaveURL(/section=devices$/)
})

test('a silent device is reported', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/wizard')
  await addInverter(page, '10.0.0.99')
  await expect(page.getByText(/Das Gerät hat nicht geantwortet: .*i\/o timeout/)).toBeVisible()
})

test('a stored device is edited in the list and a rejected save is explained', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=devices')
  const shelly = page.getByRole('region', { name: 'shelly' })
  await shelly.getByRole('button', { name: /shelly/ }).first().click()
  await shelly.getByRole('checkbox', { name: /grid/ }).uncheck()
  await page.getByRole('button', { name: 'Konfiguration speichern' }).click()
  await expect(page.getByText('exactly one grid meter is required, found none')).toBeVisible()
  await page.getByRole('button', { name: 'Änderungen verwerfen' }).click()
  await expect(page.getByRole('button', { name: 'Konfiguration speichern' })).toHaveCount(0)
})

test('an empty site leads to adding the first device', async ({ page }) => {
  await mockServer(page, { ...site, meters: [], devices: [] }, { me: admin })
  await page.goto('/')
  await page.getByRole('link', { name: 'Einrichtungsassistent starten' }).click()
  await expect(page).toHaveURL(/section=devices&add=1/)
})

test('leaving asks before typed or unsaved device entries are lost', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=devices')
  const shelly = page.getByRole('region', { name: 'shelly' })
  const row = shelly.getByRole('button', { name: /shelly/ }).first()
  const asked: string[] = []
  page.on('dialog', (d) => {
    asked.push(d.message())
    void d.dismiss()
  })
  // An untouched editor closes without a question.
  await row.click()
  await row.click()
  await expect(row).toHaveAttribute('aria-expanded', 'false')
  expect(asked).toEqual([])
  await row.click()
  await shelly.getByLabel('Adresse', { exact: true }).fill('http://10.0.0.99')
  await row.click()
  await expect(row).toHaveAttribute('aria-expanded', 'true')
  await page.locator('a[href="/status"], a[href="/day"]').first().click()
  await expect(page).toHaveURL(/section=devices/)
  expect(asked).toEqual(Array(2).fill('Ungespeicherte Änderungen verwerfen?'))
})

test('a pasted address becomes host and port', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/wizard')
  await addInverter(page, 'http://10.0.0.20:1502/')
  await expect(page.getByLabel('Host oder IP-Adresse')).toHaveValue('10.0.0.20')
  await expect(page.getByLabel('Port', { exact: true })).toHaveValue('1502')
})
