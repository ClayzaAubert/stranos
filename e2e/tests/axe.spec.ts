import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'
import { mockApi, projectId, releaseId } from '../fixtures'

const targets = [
  { name: 'projects', path: '/', ready: 'Projects' },
  { name: 'project-overview', path: `/projects/${projectId}`, ready: 'blog' },
  { name: 'deployments', path: `/projects/${projectId}/deployments`, ready: 'Deployments' },
  { name: 'deployment-detail', path: `/deployments/${releaseId}`, ready: 'Deployment #8' },
  { name: 'settings', path: `/projects/${projectId}/settings`, ready: 'Environment variables' },
  { name: 'setup', path: '/setup', ready: 'Setup status' },
  { name: 'new-project', path: '/projects/new', ready: 'Import a repository' },
]

for (const width of [360, 1280]) {
  test.describe(`axe ${width}px`, () => {
    test.use({ viewport: { width, height: width === 360 ? 800 : 900 } })
    for (const target of targets) {
      test(`${target.name} has no serious or critical axe violations`, async ({ page }) => {
        await mockApi(page)
        await page.goto(target.path)
        await expect(page.getByRole('heading', { name: target.ready, exact: false }).first()).toBeVisible()
        const results = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa'])
          .analyze()
        const bad = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
        expect(bad.map((v) => `${v.id} (${v.impact}): ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      })
    }
  })
}
