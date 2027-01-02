import { ChevronRight } from './shared'
export function SRow({
  icon: Icon,
  label,
  detail,
  next,
  children,
  tone = '',
  ...props
}) {
  const Tag = next ? 'button' : 'div'
  return (
    <Tag className={'sf-row ' + tone} onClick={next} {...props}>
      {Icon && <Icon />}
      <span className="grow">
        <b>{label}</b>
        {detail && <small>{detail}</small>}
      </span>
      {children}
      {next && <ChevronRight />}
    </Tag>
  )
}
export function LocalToggle({ value, set, label }) {
  return (
    <button
      role="switch"
      aria-checked={value}
      className="sf-toggle"
      aria-label={label}
      onClick={() => set(!value)}
    >
      <i />
    </button>
  )
}
