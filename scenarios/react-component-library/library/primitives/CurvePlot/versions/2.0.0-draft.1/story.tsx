import { CurvePlot, type CurvePlotProps } from "./CurvePlot";

type StoryProps = { args: CurvePlotProps };

export function Default({ args }: StoryProps) {
  return <CurvePlot {...args} />;
}
