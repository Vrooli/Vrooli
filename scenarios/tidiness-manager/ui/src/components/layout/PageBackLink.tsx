import { ArrowLeft } from "lucide-react";
import { Link } from "react-router-dom";

export function PageBackLink({ to }: { to: string }) {
  return (
    <Link
      to={to}
      aria-label="Go back to previous page"
      className="!normal-case inline-flex w-fit items-center text-slate-400 hover:text-slate-50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2"
    >
      <ArrowLeft className="mr-2 h-4 w-4" aria-hidden="true" />
      Back
    </Link>
  );
}
