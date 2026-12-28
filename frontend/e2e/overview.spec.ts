import { readFileSync } from 'node:fs'
import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'
import type { SiteModel } from '../src/api/types'
import { pvGrid } from '../src/overview/fixtures'
import { mockServer } from './mock'
import { shoot } from './shoot'

// Gate 2: the overview renders from /api/v1/site for R1, R3 and R4 (the bodies the Go
// replay test pins in internal/app/testdata) and PV-only, light and dark, desktop and
// phone (projects), and passes axe (spec 15).
const golden = (name: string): SiteModel =>
  JSON.parse(
    readFileSync(new URL(`../../internal/app/testdata/site-${name}.json`, import.meta.url), 'utf8'),
  ) as SiteModel
const online = (s: SiteModel): SiteModel => ({
  ...s,
  name: 'Zuhause',
  data_since: '2025-03-01',
  devices: [...new Set(s.meters.map((m) => m.device))].map((id) => ({
    id,
    profile: 'test/profile',
    verified: true,
    state: 'online',
  })),
})

const setups: Record<string, SiteModel> = {
  r1: online(golden('r1')),
  r3: online(golden('r3')),
  r4: online(golden('r4')),
  'pv-only': online(pvGrid),
}

for (const [name, site] of Object.entries(setups)) {
  for (const scheme of ['light', 'dark'] as const) {
    test(`overview ${name} ${scheme}`, async ({ page }, info) => {
      await page.emulateMedia({ colorScheme: scheme })
      await mockServer(page, site)
      await page.goto('/')
      await expect(page.getByRole('heading', { name: 'Übersicht', level: 1 })).toBeVisible()
      // Live values, energy and (desktop) the lazy chart have arrived.
      await expect(page.getByRole('button', { name: /Datenqualität/ })).toContainText('96 %')
      await expect(page.getByText('Heute', { exact: true }).first()).toBeVisible()
      if (info.project.name === 'desktop') {
        await expect(page.locator('[role="img"] svg').last()).toBeVisible()
      } else {
        await expect(page.getByText('Heute (läuft)')).toBeVisible()
      }

      // The shell scrolls inside <main>, so grow the viewport until main shows everything.
      await shoot(page, `overview-${name}-${scheme}.png`)
    })
  }
}

test('overview holds large energy figures', async ({ page }, info) => {
  await mockServer(page, setups.r4!, { scale: 1000 })
  if (info.project.name === 'desktop') await page.setViewportSize({ width: 1280, height: 900 })
  await page.goto('/')
  await expect(page.getByText('3.579.600,0').or(page.getByText('3.900,0 kWh')).first()).toBeVisible()
  await expect(page.locator('main table').first()).toBeVisible()
  await page.evaluate(() => document.fonts.ready)
  // Nothing may reach out of its card, and the page may not scroll sideways.
  const spilled = await page.evaluate(() =>
    [...document.querySelectorAll('main, main .glass')]
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.textContent?.slice(0, 40)}: ${el.scrollWidth} > ${el.clientWidth}`),
  )
  expect(spilled).toEqual([])
  await expect(page).toHaveScreenshot('overview-large-figures.png')
})

test('the data quality popover', async ({ page }) => {
  await mockServer(page, setups.r4!)
  await page.goto('/')
  await page.getByRole('button', { name: /Datenqualität/ }).click()
  const popover = page.getByRole('dialog', { name: 'Datenqualität' })
  await expect(popover.getByText('Zuletzt')).toBeVisible()
  await page.evaluate(() => document.fonts.ready)
  await expect(page).toHaveScreenshot('data-quality.png')
  const axe = await new AxeBuilder({ page }).include('dialog[open]').analyze()
  expect(axe.violations.map((v) => v.id)).toEqual([])
})

test('a phone sheet keeps its handle, locks the page and closes with a swipe', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone', 'compact layout only')
  await page.setViewportSize({ width: 412, height: 600 })
  await mockServer(page, setups.r4!)
  await page.goto('/')
  const opener = page.getByRole('button', { name: /Datenqualität/ })
  const sheet = page.getByRole('dialog', { name: 'Datenqualität' })
  await expect(opener).toBeVisible()
  const cdp = await page.context().newCDPSession(page)
  const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', y?: number) =>
    cdp.send('Input.dispatchTouchEvent', { type, touchPoints: y === undefined ? [] : [{ x: 200, y }] })
  const swipe = async (from: number, to: number) => {
    await touch('touchStart', from)
    for (let i = 1; i <= 10; i++) await touch('touchMove', from + ((to - from) * i) / 10)
    await touch('touchEnd')
  }
  const scrolled = () =>
    page.evaluate(() => [document.documentElement.scrollTop, document.querySelector('main')!.scrollTop])

  await opener.tap()
  await expect(sheet.getByText('Zuletzt')).toBeAttached()
  await swipe(500, 150)
  await expect.poll(() => sheet.evaluate((d) => d.scrollTop)).toBeGreaterThan(0)
  await swipe(500, 150)
  expect(await scrolled()).toEqual([0, 0])
  const top = async () => (await sheet.boundingBox())!.y
  const handle = sheet.locator('.grab')
  expect((await handle.boundingBox())!.y - (await top())).toBeLessThan(3)

  const from = (await top()) + 20
  await swipe(from, from + 350)
  await expect(sheet).toBeHidden()
  await opener.tap()
  await expect(sheet).toBeInViewport()
  await expect.poll(top).toBeCloseTo(from - 20, 0)
})

test('a phone sheet that fits leaves no swipe to the page', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone', 'compact layout only')
  // Tall from the start: a resize under an open sheet would race the swipes.
  await page.setViewportSize({ width: 412, height: 1200 })
  await mockServer(page, setups.r4!)
  await page.goto('/')
  await page.getByRole('button', { name: /Datenqualität/ }).tap()
  const sheet = page.getByRole('dialog', { name: 'Datenqualität' })
  await expect(sheet.getByText('Zuletzt')).toBeAttached()
  await page.waitForLoadState('networkidle')
  // The premise: nothing to scroll, so overscroll-behavior does not hold the swipe.
  await expect.poll(() => sheet.evaluate((d) => d.scrollHeight - d.clientHeight)).toBe(0)
  await page.evaluate(() => {
    const seen: boolean[] = []
    Object.assign(window, { seen })
    window.addEventListener('touchmove', (e) => seen.push(e.defaultPrevented))
  })
  const cdp = await page.context().newCDPSession(page)
  const top = (await sheet.boundingBox())!.y
  // On the sheet, then on the dimmed area above it.
  for (const y of [top + 200, top / 2]) {
    const at = (dy: number) => [{ x: 200, y: y - dy }]
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: at(0) })
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: at(80) })
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  }
  const seen = () => page.evaluate(() => (window as unknown as { seen: boolean[] }).seen)
  await expect.poll(seen).toEqual([true, true])
})

test('trend pins a day with its links', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'the trend chart is a desktop widget')
  await mockServer(page, setups.r4!)
  await page.goto('/')
  const chart = page.locator('[role="img"] svg').last()
  await expect(chart).toBeVisible()
  const box = (await chart.boundingBox())!
  await page.mouse.click(box.x + box.width * 0.5, box.y + box.height * 0.5)
  const report = page.getByRole('link', { name: 'Tagesreport öffnen' })
  await expect(report).toBeVisible()
  await page.mouse.move(0, 0)
  await expect(report).toBeVisible()
  await page.getByRole('button', { name: 'Auswahl aufheben' }).click()
  await expect(report).toHaveCount(0)
})

test('phone bar holds the daily pages, the rest is under More', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone', 'compact layout only')
  await mockServer(page, setups.r4!)
  await page.goto('/')
  const bar = page.getByRole('navigation', { name: 'Navigation', exact: true })
  await expect(bar.getByRole('link')).toHaveText(['Übersicht', 'Tag', 'Verlauf', 'Berichte'])
  const more = bar.getByRole('button', { name: 'Mehr' })
  await more.click()
  await page.getByRole('link', { name: 'Geräte' }).click()
  await expect(page.getByRole('heading', { name: 'Geräte', level: 1 })).toBeVisible()
  // The popover closes on navigation; its item stays marked on its pages.
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(more).toHaveClass(/tab-on/)
  await more.click()
  await page.getByRole('link', { name: 'Einstellungen' }).click()
  await page.getByRole('button', { name: /^Sprache: Deutsch/ }).click()
  await page.getByRole('option', { name: 'English' }).click()
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible()
})

test('power now folds to bars and opens a breakdown without a focus ring', async ({ page }, info) => {
  test.skip(info.project.name !== 'phone', 'compact layout only')
  await mockServer(page, setups.r4!)
  await page.goto('/')
  const card = page.locator('section').filter({ hasText: 'Leistung jetzt' })
  await expect(card.getByRole('button', { name: /^Wallbox \d/ })).toHaveCount(2) // bar and list
  await expect(card.getByText(/×/)).toHaveCount(0)
  const tall = (await card.boundingBox())!.height

  // A breakdown: the dialog holds the focus, not its close button.
  await card.getByRole('button', { name: /^Wallbox \d/ }).last().tap()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Fertig' })).not.toBeFocused()
  await dialog.getByRole('button', { name: 'Fertig' }).tap()

  // Battery and grid spell out their direction instead of a sign.
  await card.getByRole('button', { name: /Ladestand der Batterie/ }).tap()
  await expect(dialog.getByRole('definition').first()).toHaveText(/^entlädt\s+1,2\s*kW$/)
  await expect(dialog.getByRole('definition').filter({ hasText: /−|-\d/ })).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Fertig' }).tap()

  // A bar segment opens its breakdown too, and does not fold the card.
  await card.getByRole('button', { name: /^PV \d/ }).first().tap()
  await expect(dialog.getByRole('heading', { name: 'PV' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Fertig' }).tap()
  await expect(card.getByText('Wallbox', { exact: true }).first()).toBeVisible()

  // Only the title button folds: row titles and the battery chip stay, values go.
  const fold = card.getByRole('button', { name: 'Leistung jetzt: nur Balken' })
  await expect(fold).toHaveAttribute('aria-expanded', 'true')
  await fold.tap()
  const unfold = card.getByRole('button', { name: 'Leistung jetzt: Werte zeigen' })
  await expect(unfold).toHaveAttribute('aria-expanded', 'false')
  await expect(card.getByText('Woher')).toBeVisible()
  await expect(card.getByText('Wohin')).toBeVisible()
  // The total stays when the values fold away.
  await expect(card.getByText(/^gesamt 5,5\s*kW$/)).toBeVisible()
  await expect(card.getByRole('button', { name: /^Wallbox \d/ })).toHaveCount(1) // the segment
  await expect(card.getByRole('button', { name: /Ladestand der Batterie/ })).toBeVisible()
  await expect.poll(async () => (await card.boundingBox())!.height).toBeLessThan(tall - 40)
  await page.reload()
  await expect(unfold).toBeVisible()
  await unfold.tap()
  await expect(card.getByText('5,5 kW').first()).toBeVisible()
})

test('manual update check answers in place', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'one layout is enough')
  let server = '1.0.0-e2e'
  await mockServer(page, setups.r4!, { version: () => server })
  // Open without a login: language, theme, version and update check.
  await page.goto('/settings?section=app')
  const check = page.getByRole('button', { name: 'Nach Updates suchen' })
  await check.click()
  await expect(page.getByRole('status').filter({ hasText: 'ist aktuell' })).toBeVisible()
  await expect(page.getByText(/^Neue Version/)).toHaveCount(0)
  // The server was updated: the check says so and the banner appears, dismissible.
  server = '1.1.0-e2e'
  await check.click()
  await expect(page.getByRole('button', { name: 'Neue Version 1.1.0-e2e – neu laden' })).toBeVisible()
  await expect(page.getByText('Neue Version 1.1.0-e2e verfügbar.')).toBeVisible()
  await page.getByRole('button', { name: 'Hinweis schließen' }).click()
  await expect(page.getByText('Neue Version 1.1.0-e2e verfügbar.')).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Einstellungen', level: 1 })).toBeVisible()
  await expect(page.getByText('Neue Version 1.1.0-e2e verfügbar.')).toHaveCount(0)
})


// A notched phone (iPhone 15: 393 × 852, insets 59 / 34). Chromium has no real insets, so
// the test sets the inset variables and draws the island and the home indicator.
for (const path of ['/', '/day?date=2026-11-18', 'more', 'banner']) {
  test(`notch ${path}`, async ({ page }, info) => {
    test.skip(info.project.name !== 'phone', 'compact layout only')
    await page.setViewportSize({ width: 393, height: 852 })
    await mockServer(page, setups.r4!, path === 'banner' ? { version: () => '1.1.0-e2e' } : {})
    await page.goto(path === 'more' || path === 'banner' ? '/' : path)
    await expect(page.locator('h1')).toBeVisible()
    if (path === 'more') await page.getByRole('button', { name: 'Mehr' }).click()
    if (path === 'banner') await expect(page.getByText(/^Neue Version/)).toBeVisible()
    if (path.startsWith('/day')) {
      await expect(page.getByRole('button', { name: /Datenqualität/ })).toBeVisible()
      await expect(page.locator('[role="img"] svg')).toHaveCount(3)
    }
    await page.addStyleTag({
      content: `:root { --safe-top: 59px; --safe-bottom: 34px; }
        body::before, body::after { content: ''; position: fixed; z-index: 99; left: 50%;
          transform: translateX(-50%); background: #000; border-radius: 99px; }
        body::before { top: 11px; width: 126px; height: 37px; }
        body::after { bottom: 8px; width: 134px; height: 5px; }`,
    })
    await page.evaluate(() => document.fonts.ready)
    await page.waitForTimeout(300)
    await expect(page).toHaveScreenshot(`notch-${path === '/' ? 'overview' : path.replace(/^\//, '').replace(/[?=&]+/g, '-')}.png`)
  })
}

// Some phone browsers ring the button a dialog focuses by itself: the dialog takes the focus.
test('an opened dialog takes the focus itself', async ({ page }) => {
  await mockServer(page, setups.r4!)
  await page.goto('/reports?from=2026-10-01&to=2026-10-31')
  const phone = test.info().project.name === 'phone'
  await page.getByRole('button', { name: /Datenqualität/ }).click()
  const quality = page.getByRole('dialog', { name: 'Datenqualität' })
  await expect(quality).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(quality).toHaveCount(0)
  if (phone) await page.getByRole('button', { name: /Letzter Monat/ }).click()
  await page.getByRole('button', { name: /^Zeitraum:/ }).click()
  await expect(page.getByRole('dialog', { name: 'Zeitraum' }).last()).toBeFocused()
})

test('a flow node opens a popover beside it', async ({ page }, info) => {
  test.skip(info.project.name !== 'desktop', 'the flow is not on phones')
  // Tall enough for the whole page: the resize of `shoot` would close a popover.
  await page.setViewportSize({ width: 1440, height: 1200 })
  await mockServer(page, setups.r4!)
  await page.goto('/')
  const node = page.locator('button.node[title^="PV"]')
  await node.click()
  const popover = page.getByRole('dialog', { name: 'PV' })
  await expect(popover.getByRole('link', { name: 'Tagesverlauf öffnen' })).toBeVisible()
  await expect(popover.getByRole('heading', { name: 'Heute' })).toBeVisible()
  await shoot(page, 'flow-popover.png')
  await page.keyboard.press('Escape')
  await expect(popover).toHaveCount(0)
  await expect(node).toBeFocused()
  // Every node opens inside the window and clear of itself, from the first frame on.
  for (const name of ['PV', 'Netz', 'Batterie', 'Haus', 'Wärmepumpe']) {
    const other = page.locator(`button.node[title^="${name}"]`)
    await other.click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    const [n, p] = [(await other.boundingBox())!, (await dialog.boundingBox())!]
    expect(p.x >= n.x + n.width || p.x + p.width <= n.x || p.y >= n.y + n.height).toBe(true)
    expect(p.y).toBeGreaterThanOrEqual(0)
    expect(p.y + p.height).toBeLessThanOrEqual(page.viewportSize()!.height)
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
  }
})
