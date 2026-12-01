import { Resizable, type ResizableProps } from "./Resizable";

/** The block axis resizes against a container with a definite block size; a grid cell stretches the region to it. */
export function Sized({ args }: { args: ResizableProps }) {
  return (
    <div style={{ display: "grid", blockSize: 260 }}>
      <Resizable {...args} />
    </div>
  );
}
