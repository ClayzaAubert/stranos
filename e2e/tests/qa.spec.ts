import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { mockApi, projectId, releaseId } from '../fixtures'

const viewports = [
  { name: '360', width: 360, height: 800 },
  { name: '768', width: 768, height: 1024 },
  { name: '1280', width: 1280, height: 900 },
]

const pages = [
  { name: 'projects', path: '/', ready: 'Projects' },
  { name: 'project-overview', path: `/projects/${projectId}`, ready: 'blog' },
  { name: 'deployments', path: `/projects/${projectId}/deployments`, ready: 'Deployments' },
  { name: 'deployment-detail', path: `/deployments/${releaseId}`, ready: 'Deployment #8' },
  { name: 'settings', path: `/projects/${projectId}/settings`, ready: 'Environment variables' },
  { name: 'setup', path: '/setup', ready: 'Setup status' },
  { name: 'new-project', path: '/projects/new', ready: 'Import a repository' },
]

async function assertNoHorizontalScroll(page: Page) {
  const overflow = await page.evaluate(() => {
    const doc = document.documentElement
    return doc.scrollWidth - doc.clientWidth
  })
  expect(overflow, 'horizontal overflow in px').toBeLessThanOrEqual(1)
}

for (const vp of viewports) {
  test.describe(`layout ${vp.name}px`, () => {
    test.use({ viewport: { width: vp.width, height: vp.height } })

    for (const target of pages) {
      test(`${target.name} fits and renders`, async ({ page }) => {
        const errors: string[] = []
        page.on('pageerror', (err) => errors.push(err.message))
        page.on('dialog', async (dialog) => {
          errors.push(`native dialog: ${dialog.type()} ${dialog.message()}`)
          await dialog.dismiss()
        })
        await mockApi(page)
        await page.goto(target.path)
        await expect(page.getByRole('heading', { name: target.ready, exact: false }).first()).toBeVisible()
        await assertNoHorizontalScroll(page)
        await page.screenshot({ path: `qa/screens/${target.name}-${vp.name}.png`, fullPage: true })
        expect(errors).toEqual([])
      })
    }
  })
}
