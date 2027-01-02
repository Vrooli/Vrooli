import {cleanup,screen} from "@testing-library/react";
import {afterEach,it,expect} from "vitest";
import {renderWithProviders} from "../../test-utils";
import {SelectControl} from "./select-control";

afterEach(cleanup);
it("keeps nested options, text and disabled states while ignoring unrelated children",()=>{
 renderWithProviders(<SelectControl aria-label="Place">
  {"ignored"}<span>ignored</span>
  <><option>Choose</option><option disabled value="1">Room {1}</option><option value="2"><strong>Room 2</strong></option></>
 </SelectControl>);
 expect(screen.getAllByRole("option")).toHaveLength(3);
 expect(screen.getByRole("option",{name:"Room 1"})).toBeDisabled();
 expect(screen.getByRole("option",{name:"Room 2"})).toHaveValue("2");
});
