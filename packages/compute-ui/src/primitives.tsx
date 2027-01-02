import type { LucideIcon } from 'lucide-react';
import { ChevronDown, ChevronRight, CircleAlert, LoaderCircle, Minus, Plus } from 'lucide-react';
import { useId } from 'react';
import type { ButtonHTMLAttributes, ReactNode } from 'react';
import { useCompute } from './context.js';

const cx = (...names: (string | false | undefined)[]): string => names.filter(Boolean).join(' ');

type Plain = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'type'>;

interface ButtonProps extends Plain {
  /** go: the main one. danger: can't be taken back. red: leads to something that can't. */
  look?: 'plain' | 'go' | 'danger' | 'red' | 'mint' | 'clear';
  icon?: LucideIcon;
  wide?: boolean;
  /** Shows that it was pressed and is being worked on. */
  busy?: boolean;
  /** Sends the form it is in. */
  submit?: boolean;
}

export function Button({ look = 'plain', icon: Icon, wide, busy, submit, className, children, disabled, ...rest }: ButtonProps) {
  return (
    <button
      type={submit ? 'submit' : 'button'}
      className={cx('vc-b', look !== 'plain' && `vc-b-${look}`, wide && 'vc-wide', className)}
      disabled={disabled === true || busy === true}
      aria-busy={busy || undefined}
      {...rest}
    >
      {busy ? <LoaderCircle className="vc-turn" size={19} aria-hidden="true" /> : Icon && <Icon size={19} aria-hidden="true" />}
      <span>{children}</span>
    </button>
  );
}

interface TextButtonProps extends Plain {
  icon?: LucideIcon;
}

export function TextButton({ icon: Icon = ChevronRight, className, children, ...rest }: TextButtonProps) {
  return (
    <button type="button" className={cx('vc-link', className)} {...rest}>
      <span>{children}</span>
      <Icon size={18} aria-hidden="true" />
    </button>
  );
}

interface IconButtonProps extends Plain {
  icon: LucideIcon;
  label: string;
  size?: number;
}

export function IconButton({ icon: Icon, label, size = 20, className, children, ...rest }: IconButtonProps) {
  return (
    <button type="button" className={cx('vc-i', className)} aria-label={label} {...rest}>
      <Icon size={size} aria-hidden="true" />
      {children}
    </button>
  );
}

interface SegmentsProps<T extends string> {
  label: string;
  value: T;
  options: readonly { value: T; label: string }[];
  onChange: (value: T) => void;
}

export function Segments<T extends string>({ label, value, options, onChange }: SegmentsProps<T>) {
  return (
    <div className="vc-seg" role="group" aria-label={label} style={{ gridTemplateColumns: `repeat(${String(options.length)}, 1fr)` }}>
      {options.map(option => (
        <button key={option.value} type="button" aria-pressed={option.value === value} onClick={() => { onChange(option.value); }}>
          {option.label}
        </button>
      ))}
    </div>
  );
}

interface SwitchProps {
  label: string;
  note?: string;
  on: boolean;
  disabled?: boolean;
  onChange: (on: boolean) => void;
}

export function Switch({ label, note, on, disabled, onChange }: SwitchProps) {
  const id = useId();
  return (
    <button
      type="button"
      className="vc-tog"
      role="switch"
      aria-checked={on}
      aria-labelledby={id}
      aria-describedby={note ? `${id}n` : undefined}
      disabled={disabled}
      onClick={() => { onChange(!on); }}
    >
      <span>
        <b id={id}>{label}</b>
        {note && <small id={`${id}n`}>{note}</small>}
      </span>
      <i aria-hidden="true" />
    </button>
  );
}

interface StepperProps {
  label: string;
  value: string;
  onLess?: (() => void) | undefined;
  onMore?: (() => void) | undefined;
}

/** Less and more around a value. Leave a side out when it can't go further. */
export function Stepper({ label, value, onLess, onMore }: StepperProps) {
  const { w } = useCompute();
  return (
    <div className="vc-count" role="group" aria-label={label}>
      <button type="button" aria-label={w.common.less(label)} disabled={!onLess} onClick={onLess}><Minus size={18} aria-hidden="true" /></button>
      <output aria-live="polite">{value}</output>
      <button type="button" aria-label={w.common.more(label)} disabled={!onMore} onClick={onMore}><Plus size={18} aria-hidden="true" /></button>
    </div>
  );
}

interface SliderProps {
  label: string;
  value: number;
  min: number;
  max: number;
  step: number;
  text: string;
  onChange: (value: number) => void;
  /** Called when the person lets go, for a value that is saved. */
  onSettle?: (value: number) => void;
}

export function Slider({ label, value, min, max, step, text, onChange, onSettle }: SliderProps) {
  const settle = onSettle && (() => { onSettle(value); });
  const filled = `${String(Math.max(0, Math.min(100, ((value - min) / (max - min)) * 100)))}%`;
  return (
    <input
      type="range"
      className="vc-range"
      min={min}
      max={max}
      step={step}
      value={value}
      aria-label={label}
      aria-valuetext={text}
      ref={element => { element?.style.setProperty('--vc-p', filled); }}
      onChange={event => { onChange(Number(event.target.value)); }}
      onPointerUp={settle}
      onKeyUp={settle}
      onBlur={settle}
    />
  );
}

interface PickProps {
  label: string;
  value: string;
  options: readonly { value: string; label: string }[];
  onChange: (value: string) => void;
}

export function Pick({ label, value, options, onChange }: PickProps) {
  return (
    <label className="vc-pick">
      <span>{label}</span>
      <select value={value} onChange={event => { onChange(event.target.value); }}>
        {options.map(option => <option key={option.value} value={option.value}>{option.label}</option>)}
      </select>
      <ChevronDown size={18} aria-hidden="true" />
    </label>
  );
}

interface FieldProps {
  label: string;
  value: string;
  placeholder?: string;
  maxLength?: number;
  takesFocus?: boolean;
  type?: 'text' | 'email' | 'password';
  autoComplete?: string;
  onChange: (value: string) => void;
}

export function Field({ label, value, placeholder, maxLength = 200, takesFocus, type = 'text', autoComplete = 'off', onChange }: FieldProps) {
  return (
    <label className="vc-field">
      <span>{label}</span>
      <input
        type={type}
        value={value}
        placeholder={placeholder}
        maxLength={maxLength}
        autoComplete={autoComplete}
        data-autofocus={takesFocus || undefined}
        onChange={event => { onChange(event.target.value); }}
      />
    </label>
  );
}

/** One line with an icon. hot: something the person should not miss. */
export function Note({ icon: Icon = CircleAlert, hot, children }: { icon?: LucideIcon; hot?: boolean; children: ReactNode }) {
  return (
    <div className={cx('vc-note', hot && 'vc-hot')}>
      <Icon size={18} aria-hidden="true" />
      <div>{children}</div>
    </div>
  );
}

export function Progress({ value, className }: { value: number; className?: string }) {
  const width = `${String(Math.max(0, Math.min(100, value * 100)))}%`;
  return <span className={cx('vc-pg', className)} aria-hidden="true"><i style={{ width }} /></span>;
}

export function Facts({ items }: { items: readonly (readonly [label: string, value: ReactNode] | false | undefined)[] }) {
  return (
    <dl className="vc-facts">
      {items.map(item => item && <div key={item[0]}><dt>{item[0]}</dt><dd>{item[1]}</dd></div>)}
    </dl>
  );
}

/** What a computer looks like. Decorative: its name is always beside it. */
export function HardwarePicture({ kind, className }: { kind: string | undefined; className?: string }) {
  const known = ['tower', 'laptop', 'mini', 'blade', 'rack', 'cabinet', 'gpu', 'quad'];
  return <span className={cx('vc-hw', className)} data-hw={kind && known.includes(kind) ? kind : 'tower'} aria-hidden="true" />;
}

export function Spinner({ children }: { children: ReactNode }) {
  return <p className="vc-spin" role="status"><LoaderCircle size={20} aria-hidden="true" /><span>{children}</span></p>;
}

export { cx };
