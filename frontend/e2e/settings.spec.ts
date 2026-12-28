import { expect, test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import type { Me, SiteModel } from '../src/api/types'
import { shortPassword } from './admin'
import { mockServer } from './mock'
import { shoot } from './shoot'

// Login, setup and settings (spec 11.3, 11.14), light and dark, and axe.
const site = JSON.parse(
  readFileSync(new URL('../../internal/app/testdata/site-r4.json', import.meta.url), 'utf8'),
) as SiteModel
const admin: Me = { user: { id: 1, name: 'admin', via: 'session' }, setup_required: false, public_read: true }
const closed: Me = { user: null, setup_required: false, public_read: false }
const fresh: Me = { user: null, setup_required: true, public_read: true }

for (const scheme of ['light', 'dark'] as const) {
  test(`settings ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site, { me: admin })
    await page.goto('/settings')
    await expect(page.getByRole('heading', { name: 'Einstellungen', level: 1 })).toBeVisible()
    // Desktop opens the first area, the compact layout lists the areas.
    await expect(page.getByRole('navigation', { name: 'Bereiche' }).or(page.getByLabel('Name der Anlage')).first()).toBeVisible()
    await shoot(page, `settings-${scheme}.png`)
  })

  test(`login ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site, { me: closed })
    await page.goto('/day')
    await expect(page).toHaveURL(/\/login\?next=\/day/)
    await expect(page.getByRole('heading', { name: 'Anmelden' })).toBeVisible()
    await shoot(page, `login-${scheme}.png`)
  })
}

test('setup', async ({ page }) => {
  await mockServer(page, site, { me: fresh })
  await page.goto('/')
  await expect(page).toHaveURL(/\/setup$/)
  await page.getByLabel('Setup-Code').fill('000000')
  await page.getByLabel('Name').fill('admin')
  await page.getByLabel('Passwort', { exact: true }).fill(shortPassword)
  await page.getByLabel('Passwort wiederholen').fill('other')
  await page.getByRole('button', { name: 'Konto anlegen' }).click()
  await expect(page.getByText('Die Passwörter stimmen nicht überein.')).toBeVisible()
  await page.getByLabel('Passwort wiederholen').fill(shortPassword)
  await page.getByRole('button', { name: 'Konto anlegen' }).click()
  await expect(page.getByText('Der Setup-Code ist falsch.')).toBeVisible()
  await page.getByLabel('Setup-Code').fill('123456')
  await page.getByRole('button', { name: 'Konto anlegen' }).click()
  await expect(page.getByText(/Das Passwort ist zu kurz/)).toBeVisible()
  await shoot(page, 'setup.png')
})

test('login returns to the page asked for', async ({ page }) => {
  let me: Me = closed
  await mockServer(page, site, { me: closed })
  await page.route('**/api/v1/auth/me', (r) =>
    r.fulfill({ contentType: 'application/json', body: JSON.stringify(me) }),
  )
  await page.goto('/history')
  await page.getByLabel('Name').fill('admin')
  await page.getByLabel('Passwort').fill('wrong')
  await page.getByRole('button', { name: 'Anmelden' }).click()
  await expect(page.getByText('Name oder Passwort falsch.')).toBeVisible()
  me = admin
  await page.getByLabel('Passwort').fill('correct horse battery')
  await page.getByRole('button', { name: 'Anmelden' }).click()
  await expect(page).toHaveURL(/\/history$/)
})

test('settings take a custom value and show field problems', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=plant')
  const interval = page.getByRole('group', { name: 'Abfrageintervall (Standard)' })
  await interval.getByRole('button', { name: 'Eigener' }).click()
  await page.getByLabel('Abfrageintervall (Standard): eigener Wert').fill('7')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('invalid duration', { exact: false })).toBeVisible()
  await expect(page.getByLabel('Öffentlicher Lesezugriff')).toBeDisabled()
})

test('the new token shows once and passwords are typed twice', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=access')
  await page.getByLabel('Name', { exact: true }).last().fill('grafana')
  await page.getByRole('button', { name: 'Erstellen' }).click()
  await expect(page.getByText('pvm_n3w_s3cr3tvalue')).toBeVisible()
  const revoke = page.getByRole('button', { name: 'Widerrufen' })
  await revoke.click()
  await expect(page.getByRole('button', { name: 'Token „home-assistant“ widerrufen?' })).toBeVisible()

  await page.getByLabel('Passwort', { exact: true }).fill(shortPassword)
  await page.getByLabel('Passwort wiederholen').fill('different')
  await expect(page.getByText('Die Passwörter stimmen nicht überein.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Hinzufügen' })).toBeDisabled()
  await page.getByLabel('Passwort wiederholen').fill(shortPassword)
  await expect(page.getByRole('button', { name: 'Hinzufügen' })).toBeEnabled()
})

test('admin pages need a login', async ({ page }) => {
  await mockServer(page, site)
  // The settings themselves only offer what belongs to this browser.
  await page.goto('/settings?section=app')
  await expect(page.getByRole('heading', { name: 'Darstellung und Sprache' })).toBeVisible()
  await expect(page.getByRole('link', { name: /^Anlage/ })).toHaveCount(0)
  await page.goto('/settings?section=plant')
  await expect(page).toHaveURL(/\/login\?next=\/settings(\?|%3F)section(=|%3D)plant$/)
  await expect(page.getByRole('link', { name: 'Zurück zur Übersicht' })).toBeVisible()
})

test('retention choices name one year in the singular', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=data')
  await expect(page.getByText('1 Jahr', { exact: true })).toBeVisible()
  await expect(page.getByText('5 Jahre', { exact: true })).toBeVisible()
})

test('an unknown address says so', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/nope')
  await expect(page.getByText('Diese Seite gibt es nicht.')).toBeVisible()
})

test('the system log filters and downloads what it shows', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=syslog')
  await expect(page.getByText('device offline')).toBeVisible()
  await page.getByRole('button', { name: 'Fehler', exact: true }).click()
  await expect(page.getByText('poll failed')).toHaveCount(0)
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Gefilterte Zeilen herunterladen (1)' }).click()
  const file = await (await download).createReadStream()
  const text = (await file.toArray()).join('')
  expect(JSON.parse(text)).toHaveLength(1)
  // A fresh load: the clicks above scrolled the page.
  await page.reload()
  await expect(page.getByText('device offline')).toBeVisible()
  await shoot(page, 'system-log.png')
})

test('the system log follows until a line is opened', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  // Every later answer brings one more line.
  let n = 0
  const line = (message: string) => ({ time: '2026-11-19T13:41:00+01:00', level: 'info', message })
  await page.route('**/api/v1/logs?*', (r) => {
    const later = new URL(r.request().url()).searchParams.get('after') !== ''
    const entries = later
      ? [line(`later ${++n}`)]
      : Array.from({ length: 60 }, (_, i) => ({ ...line(`first ${i}`), took_ms: i }))
    return r.fulfill({ json: { entries, cursor: `a:${n}`, reset: !later } })
  })
  await page.goto('/settings?section=syslog')
  const log = page.getByRole('log')
  const bottom = () => log.evaluate((v) => v.scrollHeight - v.scrollTop - v.clientHeight < 24)
  // New lines arrive and the view stays at the end; the page does not grow.
  await expect(log.getByText('later 1')).toBeInViewport({ timeout: 8000 })
  expect(await bottom()).toBe(true)
  await log.getByRole('button', { name: /first 59/ }).click()
  await expect(log.getByText('"took_ms": 59')).toBeVisible()
  // Scrolling to the fields of the last line does not resume.
  await log.evaluate((v) => (v.scrollTop = v.scrollHeight))
  await expect(page.getByRole('button', { name: /neue Zeile/ })).toBeVisible({ timeout: 8000 })
  await expect(log.getByText('later 2')).toHaveCount(0)
  await page.getByRole('button', { name: /neue Zeile/ }).click()
  await expect(log.getByText('later 2')).toBeInViewport()
  await expect(page.getByRole('button', { name: 'Live' })).toHaveAttribute('aria-pressed', 'true')
})

test('the database download asks for the password', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=data')
  await page.getByRole('button', { name: 'Datenbank herunterladen…' }).click()
  await shoot(page, 'database-download.png')
  const password = page.getByLabel('Dein Passwort')
  await password.fill('wrong')
  await password.press('Enter')
  await expect(page.getByRole('alert')).toHaveText('Passwort falsch.')
  await expect(page).toHaveURL(/section=data/)
  await password.fill('right')
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Herunterladen', exact: true }).click()
  expect((await download).suggestedFilename()).toBe('pvmon-20261119.db')
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('the update notice covers nothing on the login page', async ({ page }) => {
  if (test.info().project.name === 'phone') await page.setViewportSize({ width: 360, height: 640 })
  await mockServer(page, site, { version: () => '1.1.0-e2e' })
  await page.goto('/login')
  await expect(page.getByRole('button', { name: 'Später' })).toBeVisible()
  // A click fails when another element covers its target.
  await page.getByRole('link').last().click({ trial: true, timeout: 2000 })
  await page.getByRole('button', { name: 'Anmelden' }).click({ trial: true, timeout: 2000 })
})

test('a held button shrinks and darkens', async ({ page }) => {
  await mockServer(page, site, { me: admin })
  await page.goto('/settings?section=data')
  const button = page.getByRole('button', { name: 'Datenbank herunterladen…' })
  await button.hover()
  await page.mouse.down()
  await expect(button).toHaveCSS('filter', 'brightness(0.88)')
  // The tests ask for reduced motion: only the tone changes until motion is allowed.
  await expect(button).toHaveCSS('scale', 'none')
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await expect(button).toHaveCSS('scale', '0.96')
  await page.mouse.up()
  // A press at the very edge, which the shrunk button no longer covers, still clicks.
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await button.hover()
  const box = (await button.boundingBox())!
  await page.mouse.click(box.x + 1, box.y + box.height / 2, { delay: 300 })
  await expect(page.getByRole('dialog')).toBeVisible()
})
