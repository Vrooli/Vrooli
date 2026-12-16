import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import {
  Loader2,
  Trash2,
  CheckCircle,
  XCircle,
  AlertCircle,
} from "lucide-react";
import { deleteDesktopBuild } from "../../lib/api";

interface DeleteButtonProps {
  scenarioName: string;
}

export function DeleteButton({ scenarioName }: DeleteButtonProps) {
  const queryClient = useQueryClient();
  const [showConfirm, setShowConfirm] = useState(false);
  const [confirmText, setConfirmText] = useState("");

  const deleteMutation = useMutation({
    mutationFn: () => deleteDesktopBuild(scenarioName),
    onSuccess: () => {
      setShowConfirm(false);
      setConfirmText("");
      void queryClient.invalidateQueries({
        queryKey: ["scenarios-desktop-status"],
      });
    },
  });

  const isDeleting = deleteMutation.isPending;
  const isSuccess = deleteMutation.isSuccess;
  const isFailed = deleteMutation.isError;

  if (isSuccess) {
    return (
      <Badge tone="neutral" className="gap-1">
        <CheckCircle className="h-3 w-3" />
        Deleted
      </Badge>
    );
  }

  if (isFailed) {
    return (
      <div className="flex gap-2">
        <Badge tone="danger" className="gap-1">
          <XCircle className="h-3 w-3" />
          Failed
        </Badge>
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            deleteMutation.reset();
            setShowConfirm(true);
          }}
         shape="square">
          Retry
        </Button>
      </div>
    );
  }

  if (isDeleting) {
    return (
      <div className="flex items-center gap-2">
        <Loader2 className="h-4 w-4 animate-spin text-app-danger" />
        <span className="text-sm text-app-muted-foreground">Deleting...</span>
      </div>
    );
  }

  if (showConfirm) {
    const isConfirmValid = confirmText === scenarioName;

    return (
      <div className="flex flex-col gap-3 p-4 bg-[color:var(--color-danger-red-950)]/20 border border-[color:var(--color-danger-red-800)]/30 rounded">
        <div className="flex items-start gap-2">
          <AlertCircle className="h-5 w-5 text-app-danger flex-shrink-0 mt-0.5" />
          <div className="flex-1 text-sm text-[color:var(--color-danger-red-200)]">
            <p className="font-semibold text-[color:var(--color-danger-red-300)]">⚠️ Permanent Deletion</p>
            <p className="text-[color:var(--color-danger-red-300)]/90 mt-1">
              This will <strong>permanently delete</strong> all desktop files
              for <strong>{scenarioName}</strong>.
            </p>
            <p className="text-[color:var(--color-danger-red-300)]/80 mt-2 text-xs">
              This includes generated templates, built packages, and all
              configuration.
            </p>
            <p className="text-[color:var(--color-danger-red-300)]/80 mt-2 text-xs font-semibold">
              This action cannot be undone!
            </p>
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <div>
            <label
              htmlFor={`delete-confirm-${scenarioName}`}
              className="text-xs text-[color:var(--color-danger-red-300)] font-medium"
            >
              Type the scenario name "
              <span className="font-mono font-bold">{scenarioName}</span>" to
              confirm:
            </label>
            <Input
              type="text"
              id={`delete-confirm-${scenarioName}`}
              value={confirmText}
              onChange={(e) => {
                setConfirmText(e.target.value);
              }}
              placeholder={scenarioName}
              className="mt-1 font-mono text-sm"
              autoFocus
            />
          </div>

          <div className="flex gap-2 justify-end">
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setShowConfirm(false);
                setConfirmText("");
              }}
              disabled={isDeleting}
             shape="square">
              Cancel
            </Button>
            <Button
              variant="destructive"
              size="sm"
              onClick={() => {
                deleteMutation.mutate();
              }}
              disabled={!isConfirmValid}
             shape="square">
              <Trash2 className="h-3 w-3 mr-1" />
              Confirm Delete
            </Button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <Button
      variant="outline"
      size="sm"
      onClick={() => {
        setShowConfirm(true);
      }}
      disabled={isDeleting}
      className="gap-1 text-app-danger hover:text-[color:var(--color-danger-red-300)] border-[color:var(--color-danger-red-800)]/30 hover:border-[color:var(--color-danger-red-700)]/50"
     shape="square">
      <Trash2 className="h-4 w-4" />
      Delete
    </Button>
  );
}
