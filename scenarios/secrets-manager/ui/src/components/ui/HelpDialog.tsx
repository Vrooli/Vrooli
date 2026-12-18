import { useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { HelpCircle, X } from "lucide-react";
import { Button } from '@vrooli/react-component-library/Button/2';

interface HelpDialogProps {
  title: string;
  children: React.ReactNode;
}

export const HelpDialog = ({ title, children }: HelpDialogProps) => {
  const [isOpen, setIsOpen] = useState(false);

  return (
    <>
      <RclButton
        onClick={() => setIsOpen(true)}
        className="rounded-full p-1 text-app-foreground/40 transition hover:bg-app-foreground/10 hover:text-app-foreground/70"
        aria-label="Help"
      >
        <HelpCircle className="h-4 w-4"  />
      </RclButton>

      {isOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-app-background/80 p-4"
          onClick={() => setIsOpen(false)}
        >
          <div
            className="w-full max-w-lg rounded-3xl border border-app-foreground/10 bg-app-surface p-6 shadow-2xl shadow-emerald-500/20"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between">
              <h3 className="text-xl font-semibold text-app-foreground">{title}</h3>
              <Button variant="ghost" size="sm" aria-label="Close help dialog" onClick={() => setIsOpen(false)}>
                <X className="h-5 w-5" />
              </Button>
            </div>
            <div className="mt-4 space-y-3 text-sm text-app-foreground/70">
              {children}
            </div>
          </div>
        </div>
      )}
    </>
  );
};
