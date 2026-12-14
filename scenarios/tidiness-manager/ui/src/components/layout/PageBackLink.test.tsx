import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { PageBackLink } from "./PageBackLink";

describe("PageBackLink", () => {
  it("navigates to its route with an accessible name", async () => {
    const user = userEvent.setup();
    render(
      <MemoryRouter initialEntries={["/detail"]}>
        <Routes>
          <Route path="/detail" element={<PageBackLink to="/overview" />} />
          <Route path="/overview" element={<h1>Overview</h1>} />
        </Routes>
      </MemoryRouter>,
    );

    await user.click(screen.getByRole("link", { name: "Go back to previous page" }));

    expect(screen.getByRole("heading", { name: "Overview" })).toBeInTheDocument();
  });
});
