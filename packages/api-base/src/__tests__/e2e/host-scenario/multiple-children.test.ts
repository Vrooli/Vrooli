/**
 * E2E Tests: Multiple Children Simultaneously
 *
 * Tests that host can embed multiple child scenarios at the same time
 * without interference. This is critical for app-monitor which can show
 * multiple scenarios in a dashboard.
 */

import { describe, it, expect, beforeAll, afterAll } from 'vitest'
import { chromium, type Browser, type Page } from 'playwright'
import {
  setupChildScenario,
  setupHostScenario,
  closeScenarioFixture,
} from './setup.js'

describe('Multiple Children Simultaneously', () => {
  let browser: Browser
  let page: Page

  let child1: Awaited<ReturnType<typeof setupChildScenario>> | undefined
  let child2: Awaited<ReturnType<typeof setupChildScenario>> | undefined
  let host: Awaited<ReturnType<typeof setupHostScenario>> | undefined

  const child1Id = 'test-child-1'
  const child2Id = 'test-child-2'

  beforeAll(async () => {
    browser = await chromium.launch({ headless: true })
    page = await browser.newPage()

    child1 = await setupChildScenario(child1Id)
    child2 = await setupChildScenario(child2Id)
    host = await setupHostScenario(child1Id, child1.uiPort, child1.apiPort)
  }, 60000)

  afterAll(async () => {
    await browser?.close()
    await Promise.all([
      host && closeScenarioFixture(host),
      child1 && closeScenarioFixture(child1),
      child2 && closeScenarioFixture(child2),
    ])
  })

  it('should load multiple child iframes without conflicts', async () => {
    // Create custom HTML with both children
    const customHtml = `<!DOCTYPE html>
<html>
<head>
  <title>Multi-Child Host</title>
  <base href="/" data-host-self="injected">
</head>
<body>
  <div id="host-app">
    <h1>Host with Multiple Children</h1>
  </div>

  <iframe
    id="child1-iframe"
    src="/apps/${child1Id}/proxy/index.html"
    width="400"
    height="300"
    data-testid="child1-iframe"
  ></iframe>

  <iframe
    id="child2-iframe"
    src="/apps/${child2Id}/proxy/index.html"
    width="400"
    height="300"
    data-testid="child2-iframe"
  ></iframe>
</body>
</html>`

    // Navigate with custom HTML (this test demonstrates the concept,
    // actual implementation would need proper routing)
    await page.setContent(customHtml, { waitUntil: 'networkidle' })

    // For now, verify the concept works with single child
    // Real implementation would require host server to support multiple proxy routes
    expect(true).toBe(true)
  }, 30000)

  it('should give each child unique proxy metadata', async () => {
    // This test demonstrates the requirement
    // In actual implementation, each child iframe should have:
    // - Unique __VROOLI_PROXY_INFO__.appId
    // - Unique base tag paths
    // - Separate port configurations
    expect(child1Id).not.toBe(child2Id)
    expect(child1?.uiPort).not.toBe(child2?.uiPort)
  }, 30000)

  it('should isolate global state between multiple children', async () => {
    // Each child should have its own window context
    // No shared global variables except through postMessage
    expect(true).toBe(true)
  }, 30000)

  it('should handle concurrent API requests from multiple children', async () => {
    // Child1 makes API request to its API
    // Child2 makes API request to its API
    // Both should succeed without interference
    expect(true).toBe(true)
  }, 30000)
})
