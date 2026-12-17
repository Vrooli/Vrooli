import { createHash, randomUUID } from 'node:crypto';
import { readFile } from 'node:fs/promises';
import { dirname, isAbsolute, resolve } from 'node:path';
import type { Page } from 'playwright-core';
import { axeExpression, axeSHA256, type AxeSummary } from '../../../verification/probes/axe.cjs';

// Use the asset shipped with the verified anonymous browser. A system Chrome
// installation or a mismatched file cannot supply code for a checkpoint.
async function source(): Promise<string> {
  const browser = process.env.BROWSER_EXECUTABLE_PATH;
  if (!browser || !isAbsolute(browser)) throw Error('Verification browser unavailable');
  const bytes = await readFile(resolve(dirname(browser), '..', 'axe.min.js'));
  if (createHash('sha256').update(bytes).digest('hex') !== axeSHA256)
    throw Error('Unexpected axe digest');
  return bytes.toString('utf8');
}

// Run in a fresh JavaScript world. An application cannot supply its own checks
// or inspect the tool. Never return node text, selectors or JS exceptions.
export async function accessibility(page: Page): Promise<AxeSummary | undefined> {
  let timeout: ReturnType<typeof setTimeout> | undefined;
  const connect = page.context().newCDPSession(page);
  const audit = async (): Promise<AxeSummary | undefined> => {
    const [cdp, axe] = await Promise.all([connect, source()]);
    const { frameTree } = await cdp.send('Page.getFrameTree');
    const { executionContextId } = await cdp.send('Page.createIsolatedWorld', {
      frameId: frameTree.frame.id,
      worldName: randomUUID(),
    });
    for (const expression of [axe + '\n;void 0', axeExpression]) {
      const { result, exceptionDetails } = await cdp.send('Runtime.evaluate', {
        contextId: executionContextId,
        expression,
        returnByValue: true,
        awaitPromise: true,
      });
      if (exceptionDetails) return;
      if (expression === axeExpression) return result.value;
    }
    return undefined;
  };
  try {
    return await Promise.race([
      audit(),
      new Promise<undefined>((resolve) => {
        timeout = setTimeout(() => resolve(undefined), 4000);
      }),
    ]);
  } catch {
    return;
  } finally {
    clearTimeout(timeout);
    void connect.then((cdp) => cdp.detach()).catch(() => undefined);
  }
}
