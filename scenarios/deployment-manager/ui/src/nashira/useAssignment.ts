import { useNavigate, useSearchParams } from "react-router-dom";

// Task content travels in browser history state. A copied URL cannot disclose
// the instructions or recreate an approval.
export function useAssignment(app: string) {
  const navigate = useNavigate();
  const [params] = useSearchParams();
  return (subject: string, issues: string[], label?: string) =>
    navigate(
      { search: "?" + new URLSearchParams({ page: "agent", app }).toString() },
      {
        state: {
          subject,
          issues,
          label,
          store:
            params.get("page") === "stores" ? params.toString() : undefined,
        },
      },
    );
}
