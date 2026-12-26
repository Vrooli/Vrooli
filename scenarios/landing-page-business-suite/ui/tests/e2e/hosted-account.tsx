import { ActionDialogProvider } from "../../src/shared/ui/ActionDialogProvider";
import { createRoot } from "react-dom/client";
import { Suspense } from "react";
import { BrowserRouter, Routes } from "react-router-dom";
import { UserAuthProvider } from "../../src/app/providers/UserAuthProvider";
import { userAuthRoutes } from "../../src/app/routes/userAuthRoutes";
import "../../src/styles.css";

createRoot(document.getElementById("root")!).render(
  <BrowserRouter>
    <UserAuthProvider>
      <ActionDialogProvider><Suspense fallback={null}><Routes>{userAuthRoutes}</Routes></Suspense></ActionDialogProvider>
    </UserAuthProvider>
  </BrowserRouter>
);
