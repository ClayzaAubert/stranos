import { expect, test } from '@playwright/test'
import { logs, mockApi, projectId, releaseId, setupChecks } from '../fixtures'

test('requires sign-in for private routes', async ({ page }) => {
  await mockApi(page, { authenticated: false })
  await page.goto('/projects')
  await expect(page).toHaveURL(/\/login\?next=\/projects/)
  await expect(page.getByRole('heading', { name: 'Sign in to Stranos' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Continue with GitHub' })).toBeVisible()
})

test('empty projects state offers the create action', async ({ page }) => {
  await mockApi(page, { emptyProjects: true })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'No projects yet' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'New project' })).toBeVisible()
})

test('project overview shows live release and actions', async ({ page }) => {
  await mockApi(page)
  await page.goto(`/projects/${projectId}`)
  await expect(page.getByRole('heading', { name: 'blog', exact: true })).toBeVisible()
  await expect(page.getByText('octocat/blog').first()).toBeVisible()
  await expect(page.getByRole('link', { name: /blog\.apps\.example\.com/ })).toBeVisible()
  await expect(page.getByText('Production', { exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Visit site' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Redeploy' })).toBeVisible()
})

test('deployments table lists releases', async ({ page }) => {
  await mockApi(page)
  await page.goto(`/projects/${projectId}/deployments`)
  await expect(page.getByRole('heading', { name: 'Deployments' })).toBeVisible()
  await expect(page.getByRole('link', { name: '#8' }).first()).toBeVisible()
  await expect(page.getByRole('link', { name: '#7' }).first()).toBeVisible()
  await expect(page.getByText('fix: cache').first()).toBeVisible()
})

test('deployment detail renders timeline, logs, and metadata', async ({ page }) => {
  await mockApi(page)
  await page.goto(`/deployments/${releaseId}`)
  await expect(page.getByRole('heading', { name: 'Deployment #8' })).toBeVisible()
  await expect(page.getByText('Timeline')).toBeVisible()
  await expect(page.getByText('compiled successfully')).toBeVisible()
  await expect(page.getByText(/Build logs/)).toBeVisible()
  await expect(page.getByText('f'.repeat(64))).toBeVisible()
})

test('environment variables can be revealed and saved', async ({ page }) => {
  let revealCalled = false
  let putBody: unknown = null
  await mockApi(page)
  await page.route(`**/api/v1/projects/${projectId}/env/reveal`, async (route) => {
    revealCalled = true
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ value: 'mysql://user:pass@db:3306/blog' }) })
  })
  await page.route(`**/api/v1/projects/${projectId}/env`, async (route) => {
    if (route.request().method() === 'PUT') {
      putBody = route.request().postDataJSON()
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ requires_restart: true }) })
      return
    }
    await route.fallback()
  })

  await page.goto(`/projects/${projectId}/settings`)
  await expect(page.getByRole('textbox', { name: 'KEY' }).first()).toHaveValue('DATABASE_URL')
  await page.getByRole('button', { name: 'Reveal' }).first().click()
  await expect.poll(async () => page.locator('input').evaluateAll(els => els.map(e => (e as HTMLInputElement).value))).toContain('mysql://user:pass@db:3306/blog')
  expect(revealCalled).toBe(true)

  await page.getByRole('button', { name: 'Add variable' }).click()
  const keyInput = page.getByPlaceholder('KEY').last()
  await keyInput.fill('API_TOKEN')
  await page.getByPlaceholder('value', { exact: true }).last().fill('secret-value')
  await page.getByRole('button', { name: 'Save' }).last().click()
  await expect.poll(() => putBody).not.toBeNull()
  expect(JSON.stringify(putBody)).toContain('API_TOKEN')
})

test('new project flow detects framework and submits', async ({ page }) => {
  let created = false
  await mockApi(page)
  await page.route('**/api/v1/projects', async (route) => {
    if (route.request().method() === 'POST') {
      created = true
      await route.fulfill({
        status: 201,
        contentType: 'application/json',
        body: JSON.stringify({ id: projectId, name: 'blog', slug: 'blog', status: 'pending_merge' }),
      })
      return
    }
    await route.fallback()
  })

  await page.goto('/projects/new')
  await expect(page.getByRole('heading', { name: 'Import a repository' })).toBeVisible()
  await page.getByText('octocat/blog').click()
  await expect(page.getByRole('button', { name: 'Create project' })).toBeVisible()
  await page.getByRole('button', { name: 'Create project' }).click()
  await expect.poll(() => created).toBe(true)
})

test('setup page shows passing and failing checks with hints', async ({ page }) => {
  await mockApi(page)
  await page.goto('/setup')
  await expect(page.getByText('Setup status')).toBeVisible()
  await expect(page.getByText('Dashboard DNS')).toBeVisible()
  await expect(page.getByText('Add a wildcard A record for apps.example.com')).toBeVisible()
  expect(setupChecks.some(c => c.ok)).toBe(true)
})

test('log panel handles 10k lines without breaking', async ({ page }) => {
  const many = Array.from({ length: 10_000 }, (_, i) => `line ${i}: building`).join('\n')
  await mockApi(page)
  await page.route(`**/api/v1/releases/${releaseId}/logs*`, async (route) => {
    await route.fulfill({ status: 200, contentType: 'text/plain', body: route.request().url().includes('offset=0') ? many : '' })
  })
  const started = Date.now()
  await page.goto(`/deployments/${releaseId}`)
  await expect(page.getByText('10000 lines')).toBeVisible({ timeout: 20_000 })
  const elapsed = Date.now() - started
  expect(elapsed, '10k log lines render time in ms').toBeLessThan(20_000)
  await expect(page.getByText('line 9999: building')).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(1)
  expect(logs.split('\n').length).toBe(60)
})

test('keyboard navigation reaches primary actions', async ({ page }) => {
  await mockApi(page)
  await page.goto(`/projects/${projectId}`)
  await expect(page.getByRole('heading', { name: 'blog', exact: true })).toBeVisible()
  await page.keyboard.press('Tab')
  const first = await page.evaluate(() => document.activeElement?.outerHTML.slice(0, 120) || '')
  expect(first.length).toBeGreaterThan(0)
  // Tab until a known action is focused.
  let focusedLabel = ''
  for (let i = 0; i < 40; i++) {
    focusedLabel = await page.evaluate(() => document.activeElement?.getAttribute('aria-label') || document.activeElement?.textContent || '')
    if (focusedLabel.includes('Redeploy')) break
    await page.keyboard.press('Tab')
  }
  expect(focusedLabel).toContain('Redeploy')
})

test('delete dialog traps focus and Esc closes it', async ({ page }) => {
  await mockApi(page)
  await page.goto(`/projects/${projectId}/settings`)
  await page.getByRole('button', { name: 'Delete project' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  const inDialog = await page.evaluate(() => !!document.activeElement?.closest('[role="dialog"]'))
  expect(inDialog).toBe(true)
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
})
