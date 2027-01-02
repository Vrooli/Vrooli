import { useState } from 'react';
import { visitorSystem } from './browser';
import { SystemMark } from './Marks';

/** The one main action. It names the visitor's own system, and says so when nothing is out yet. */
export function GetButton({ href, released, label, className = 'go' }: { href: string; released: boolean; label: string; className?: string }) {
  const [system] = useState(visitorSystem);
  return <a className={className} href={href}>
    {released && <SystemMark system={system} />}
    <span>{released ? system ? `${label} for ${system}` : label : 'Tell me when it’s out'}</span>
  </a>;
}
