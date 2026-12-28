import type { LucideIcon } from 'lucide-react';
import { Brain, Globe, Hammer, Image, MessageCircle, WandSparkles } from 'lucide-react';

const KINDS: Record<string, LucideIcon> = {
  image: Image,
  brain: Brain,
  'message-circle': MessageCircle,
  hammer: Hammer,
  globe: Globe,
  'wand-sparkles': WandSparkles,
};

/** The icon a task kind names. A kind we have no picture for gets the general one. */
export function KindIcon({ name, size = 18 }: { name: string; size?: number }) {
  const Icon = KINDS[name] ?? WandSparkles;
  return <Icon size={size} aria-hidden="true" />;
}
