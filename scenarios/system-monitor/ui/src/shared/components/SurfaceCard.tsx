import type { ComponentProps } from 'react';
import { Card } from '@vrooli/react-component-library/Card/1';

type SurfaceCardProps = ComponentProps<typeof Card>;

/** App surface default: one place to tune framing and density across routes. */
export function SurfaceCard({ padding = 'comfortable', ...props }: SurfaceCardProps) {
  return <Card padding={padding} {...props} />;
}
