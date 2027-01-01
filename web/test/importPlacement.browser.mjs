// Run against an isolated kh ui session with all four categories loaded.
// NODE_PATH must include playwright if it isn't installed locally.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
const { chromium } = createRequire(import.meta.url)('playwright')
const url = new URL(process.argv[2])
assert.equal(url.hostname, '127.0.0.1')
const browser = await chromium.launch()
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(5000)
  await page.goto(url.href)
  for (const width of [1800, 1600, 1440, 1280, 1024, 840, 672, 560, 420, 320]) {
    await page.setViewportSize({ width, height: 800 })
    await page.locator('.active-imports-bar').waitFor()
    const controls = page.locator('.topbar button, .topbar select')
    assert.ok(await controls.evaluateAll(nodes => nodes.every(node => {
      const rect = node.getBoundingClientRect()
      return rect.left >= 0 && rect.right <= innerWidth && node.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2))
    })), `Unreachable control at ${width}px`)
    for (const name of ['Plugins', 'Skills', 'Hooks', 'Rules']) {
      const button = page.locator('.active-imports-bar button').filter({ hasText: name })
      const list = page.locator(`.import-list[aria-label="${name}"]:popover-open`)
      const check = async () => {
        await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
        const trigger = await button.boundingBox()
        const panel = await list.boundingBox()
        const gap = panel.y - trigger.y - trigger.height
        console.log(width, name, 'button x/bottom', trigger.x, trigger.y + trigger.height, 'panel x/y', panel.x, panel.y)
        const right = page.viewportSize().width - 8
        const expected = Math.min(trigger.x, right - panel.width)
        assert.ok(Math.abs(gap - 6) < 1 && Math.abs(panel.x - expected) < 1)
        assert.ok(panel.x >= 8 && panel.x + panel.width <= right + 1)
      }
      await button.waitFor()
      const trigger = await button.boundingBox()
      const provider = await page.locator('.topbar-right .model-trigger').boundingBox()
      assert.equal(trigger.height, 30)
      assert.ok(trigger.x >= 0 && trigger.x + trigger.width <= width)
      assert.ok(provider.x - trigger.x - trigger.width >= 12 || provider.y - trigger.y - trigger.height >= 12)
      assert.ok(await button.evaluate(el => el.scrollWidth <= el.clientWidth && [...el.children].every(child => {
        const rect = child.getBoundingClientRect()
        return el.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2))
      })))
      await button.click()
      await check()
      assert.equal(await button.locator('.worker-badge').textContent(), String(await list.locator('li').count()))
      if (name === 'Rules') {
        await page.setViewportSize({ width: width + 50, height: 800 })
        await check()
        await page.setViewportSize({ width, height: 800 })
        await check()
      }
      await page.keyboard.press('Escape')
      await list.waitFor({ state: 'hidden' })
      // No invoker: CSS anchor syntax can be supported but resolve to nothing.
      await button.evaluate(el => el.popoverTargetElement.showPopover())
      await check()
      await list.evaluate(el => el.hidePopover())
    }
  }
} finally {
  await browser.close()
}
