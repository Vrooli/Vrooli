import { priorityLabel, priorityTone } from '../utils/formatPriority';

interface PriorityBadgeProps {
  priority: number;
}

export const PriorityBadge = ({ priority }: PriorityBadgeProps) => (
  <span
    className={`priority-badge priority-badge--${priorityTone(priority)}`}
  >
    {priorityLabel(priority)}
  </span>
);
