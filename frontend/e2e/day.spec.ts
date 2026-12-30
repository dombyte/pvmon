import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'
import type { SiteModel } from '../src/api/types'
import { mockServer } from './mock'
import { shoot } from './shoot'

// Day view (spec 11.3): yesterday of R4, light and dark, desktop and phone, and axe.
const site = {
  ...(JSON.parse(
    readFileSync(new URL('../../internal/app/testdata/site-r4.json', import.meta.url), 'utf8'),
  ) as SiteModel),
  data_since: '2025-03-01',
}

for (const scheme of ['light', 'dark'] as const) {
  test(`day ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site)
    await page.goto('/day?date=2026-11-18')
    await expect(page.getByRole('heading', { name: 'Tagesverlauf', level: 1 })).toBeVisible()
    await expect(page.getByText('Mi., 18. Nov. 2026', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: /Datenqualität/ })).toBeVisible()
    await expect(page.locator('[role="img"] svg')).toHaveCount(3)

    await shoot(page, `day-${scheme}.png`)
  })
}

for (const scheme of ['light', 'dark'] as const) {
  test(`day energy ${scheme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await mockServer(page, site)
    await page.goto('/day?date=2026-11-18')
    await page.getByRole('button', { name: 'Energie', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Tageswerte' })).toBeVisible()
    await expect(page.locator('[role="img"] svg').filter({ visible: true })).toHaveCount(2)

    await shoot(page, `day-energy-${scheme}.png`)
  })
}

test('day navigates between days', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/day')
  await expect(page.getByRole('button', { name: 'Nächster Tag' })).toBeDisabled()
  await page.getByRole('button', { name: 'Vorheriger Tag' }).click()
  await expect(page).toHaveURL(/date=2026-11-18/)
  await page.getByRole('button', { name: 'Heute' }).click()
  await expect(page).toHaveURL(/\/day$/)
  await expect(page.getByRole('button', { name: /Datenqualität/ })).toBeVisible()
})

test('day picks a date in the calendar and splits loadpoints', async ({ page }) => {
  await mockServer(page, site)
  await page.goto('/day?date=2026-11-18')
  await page.getByRole('button', { name: /^Tag wählen:/ }).click()
  const dialog = page.getByRole('dialog', { name: 'Tag wählen' })
  await expect(dialog.getByText('November 2026')).toBeVisible()
  await expect(dialog.getByRole('button', { name: /20\. November 2026/ })).toBeDisabled()
  await dialog.getByRole('button', { name: 'Dienstag, 10. November 2026' }).click()
  await expect(page).toHaveURL(/date=2026-11-10/)

  await page.getByRole('button', { name: 'Wallbox einzeln zeigen' }).click()
  await expect(page.getByRole('button', { name: 'wb-garage', exact: true })).toBeVisible()
  await expect(page.getByText('– wb-garage')).toBeVisible()
  await page.getByRole('button', { name: 'Wallbox zusammenfassen' }).click()
  await expect(page.getByRole('button', { name: 'wb-garage', exact: true })).toHaveCount(0)
})

// Linked charts (spec 11.7): the pointer on one shows the tooltips of the others. On phones
// a chart under the bottom bar shows none.
test('day links the tooltips of its charts', async ({ page }, info) => {
  const phone = info.project.name === 'phone'
  if (!phone) await page.setViewportSize({ width: 1440, height: 900 })
  await mockServer(page, site)
  await page.goto('/day?date=2026-11-18')
  const charts = page.locator('[_echarts_instance_]').filter({ visible: true })
  const tips = charts.locator(':scope > div + div')
  const point = async () => {
    const box = (await charts.first().boundingBox())!
    const at = [box.x + box.width / 2, box.y + box.height * 0.7] as const
    await (phone ? page.touchscreen.tap(...at) : page.mouse.move(...at, { steps: 4 }))
  }

  await expect(charts).toHaveCount(3)
  if (phone) {
    // The second chart ends half under the bottom bar.
    await charts.nth(1).evaluate((el) => {
      const bar = document.querySelector<HTMLElement>('.compact-nav')!.offsetHeight
      const top = window.innerHeight - bar - el.clientHeight / 2
      document.querySelector('main')!.scrollTop += el.getBoundingClientRect().top - top
    })
    await expect(charts.nth(1)).toHaveAttribute('data-offscreen')
  }
  await point()
  await expect(tips.first()).toBeVisible()
  if (phone) await expect(tips.nth(1)).toBeHidden()
  else for (const i of [1, 2]) await expect(tips.nth(i)).toBeVisible()

  await page.getByRole('button', { name: 'Energie', exact: true }).click()
  await expect(charts).toHaveCount(2)
  await charts.first().scrollIntoViewIfNeeded()
  await point()
  await expect(tips.first()).toContainText('00:00–')
  await expect(tips).toHaveCount(2)

  // And back: a bar of the hourly chart moves the running total to the end of its hour.
  await charts.nth(1).scrollIntoViewIfNeeded()
  const box = (await charts.nth(1).boundingBox())!
  const at = [box.x + box.width / 4, box.y + box.height / 2] as const
  await (phone ? page.touchscreen.tap(...at) : page.mouse.move(...at, { steps: 4 }))
  await expect(async () => {
    const end = /–(\d\d:00)/.exec((await tips.nth(1).textContent()) ?? '')?.[1]
    await expect(tips.first()).toContainText(`00:00–${end}`, { timeout: 100 })
  }).toPass()
})

// A tooltip that sticks out of its chart widens the page, and a swipe then moves all of it.
// Reduced motion gives every element a transition of its own (main.css): both settings count.
for (const motion of ['no-preference', 'reduce'] as const) {
  test(`day keeps the tooltip inside its chart during a swipe, motion ${motion}`, async ({ page, context }, info) => {
    test.skip(info.project.name !== 'phone', 'touch only')
    await mockServer(page, site)
    await page.emulateMedia({ reducedMotion: motion })
    // ECharts throttles the tooltip by Date: the fixed clock of the mock would freeze it.
    await page.clock.install({ time: new Date('2026-11-19T13:42:05+01:00') })
    // Today: the slots still to come have no values, their tooltip has no size.
    await page.goto('/day')
    const cdp = await context.newCDPSession(page)
    const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', x?: number, y = 0) =>
      cdp.send('Input.dispatchTouchEvent', {
        type,
        touchPoints: x === undefined ? [] : [{ x, y }],
      })
    const charts = page.locator('[_echarts_instance_]').filter({ visible: true })

    for (const [view, count] of [['Leistung', 3], ['Energie', 2]] as const) {
      await page.getByRole('button', { name: view, exact: true }).click()
      await expect(charts).toHaveCount(count)
      for (const i of [0, 1]) {
        const chart = charts.nth(i)
        await chart.evaluate((el) => el.scrollIntoView({ block: 'center' }))
        await expect(chart.locator('svg')).toBeVisible()
        // Charts draw in 400 ms.
        await page.waitForTimeout(500)
        // The largest distance of the tooltip past the chart, seen in any frame.
        await chart.evaluate((el) => {
          const state = window as unknown as { past: number; shown: boolean; stop: boolean }
          Object.assign(state, { past: 0, shown: false, stop: false })
          const frame = () => {
            const tip = el.querySelector<HTMLElement>(':scope > div + div')
            const box = tip?.getBoundingClientRect()
            if (tip && box?.width && getComputedStyle(tip).visibility === 'visible') {
              state.shown = true
              state.past = Math.max(state.past, box.right - el.getBoundingClientRect().right)
            }
            if (!state.stop) requestAnimationFrame(frame)
          }
          frame()
        })
        const box = (await chart.boundingBox())!
        const y = box.y + box.height / 2
        await touch('touchStart', box.x + box.width - 5, y)
        for (let step = 1; step <= 20; step++) {
          await touch('touchMove', box.x + box.width - 5 - (step * (box.width - 40)) / 20, y)
          await page.waitForTimeout(16)
        }
        await touch('touchEnd')
        const seen = await page.evaluate(() => {
          const state = window as unknown as { past: number; shown: boolean; stop: boolean }
          state.stop = true
          return { past: state.past, shown: state.shown }
        })
        expect(seen.shown, `${view} chart ${i}`).toBe(true)
        expect(seen.past, `${view} chart ${i}`).toBeLessThanOrEqual(1)
      }
    }
    const main = page.locator('main')
    await expect(main).toHaveCSS('overflow-x', 'hidden')
    expect(await main.evaluate((el) => el.scrollLeft)).toBe(0)
  })
}
