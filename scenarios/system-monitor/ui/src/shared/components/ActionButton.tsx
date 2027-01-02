import { Button, type ButtonProps } from '@vrooli/react-component-library/Button/2';

type ActionButtonProps = ButtonProps;

export function ActionButton({ className, shape = 'square', size = 'sm', variant = 'ghost', ...props }: ActionButtonProps) {
  return (
    <Button
      {...props}
      className={className}
      variant={variant}
      shape={shape}
      size={size}
    />
  );
}
