import type { CSSProperties } from 'react';
import { describe, expect, it } from 'vitest';
import { render } from '@/test-utils';
import type { BackgroundDecor, ChromeDecor } from '../catalog';
import { computeReplayLayout } from '@/domains/replay-layout/compute';
import { ReplayStyleFrame } from './ReplayStyleFrame';

const layout = computeReplayLayout({
  canvas: { width: 320, height: 240 },
  viewport: { width: 160, height: 120 },
  browserScale: 1,
});

const backgroundDecor: BackgroundDecor = {
  containerClass: 'replay-style-frame-test',
  containerStyle: {
    backgroundImage: 'radial-gradient(circle at 20% 30%, #123456, transparent 70%)',
    backgroundColor: '#102030',
  },
  contentClass: '',
};

const chromeDecor: ChromeDecor = {
  frameClass: '',
  contentClass: '',
  header: null,
  headerHeight: 0,
};

describe('ReplayStyleFrame', () => {
  it('preserves arbitrary theme values and lets caller container styles win', () => {
    const callerStyle = {
      backgroundColor: 'color(display-p3 0.1 0.2 0.3)',
      '--caller-decoration': 'url("theme-value")',
    } as CSSProperties;

    const { container } = render(
      <ReplayStyleFrame
        backgroundDecor={backgroundDecor}
        chromeDecor={chromeDecor}
        layout={layout}
        containerStyle={callerStyle}
      >
        Replay content
      </ReplayStyleFrame>,
    );

    const root = container.querySelector('.replay-style-frame-test');
    expect(root).not.toBeNull();
    expect(root?.getAttribute('style')).toContain(
      'background-image: radial-gradient(circle at 20% 30%, rgb(18, 52, 86), transparent 70%);',
    );
    expect(root?.getAttribute('style')).toContain('background-color: color(display-p3 0.1 0.2 0.3);');
    expect(root?.getAttribute('style')).toContain('--caller-decoration: url("theme-value")');
  });
});
