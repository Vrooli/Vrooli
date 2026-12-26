import {
  DialogBody,
  DialogContent,
  DialogHeader,
  DialogRoot,
  DialogTitle,
} from "@vrooli/react-component-library/Dialog/1";

export function ModalLoading({ label }: { label: string }) {
  return (
    <DialogRoot
      open
      onOpenChange={() => {}}
      closeLabel="Modal loading status"
      className="!items-start !p-3 sm:!p-8"
    >
      <DialogContent className="!w-full !max-w-6xl !rounded-2xl !border-app-border !bg-app-surface !p-0 !shadow-2xl">
        <DialogHeader className="sr-only">
          <DialogTitle>{label}</DialogTitle>
        </DialogHeader>
        <DialogBody className="text-sm text-slate-300" role="status">
          {label}
        </DialogBody>
      </DialogContent>
    </DialogRoot>
  );
}
