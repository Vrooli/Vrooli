import { EvidenceCarousel, type EvidenceCarouselProps } from "./EvidenceCarousel";

/** The panel body and its controls are caller-supplied render props, so this supplies simple ones for the selected capture. */
export function WithContent({ args }: { args: EvidenceCarouselProps }) {
  return (
    <EvidenceCarousel
      {...args}
      renderContent={(item) => <p>{`screenshots/home-390.png (${item.status})`}</p>}
      renderControls={() => <button type="button">Retake</button>}
    />
  );
}
