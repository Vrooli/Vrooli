import { useState } from "react";
import { expect, it, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { tools } from "../api/tools.generated";
import { renderWithProviders } from "../test-utils";
import { SettingsList } from "./SettingsList";
import type { Values } from "./model";

function edit(id:string,initial:Values={}) {
  const tool=tools.find(item=>item.id===id);
  if (!tool) throw Error(id);
  const write=vi.fn();
  function Form() {
    const [values,set]=useState(initial);
    return <SettingsList settings={tool?.settings??[]} values={values} onChange={(key,value)=>{
      write(key,value);
      set({...values,[key]:value});
    }}/>;
  }
  renderWithProviders(<Form/>);
  return write;
}
const number=(name:string)=>screen.getByRole("spinbutton",{name});
const radio=(name:string)=>screen.getByRole("radio",{name});
const type=(input:HTMLElement,value:string)=>fireEvent.change(input,{target:{value}});

it("keeps a partial number local and supports enter, cancel, and an explicit slider reset",async()=>{
  const user=userEvent.setup();
  const write=edit("adjust");
  const gamma=number("Midtones");
  await user.click(gamma);
  type(gamma,"");
  type(gamma,"1.02");
  expect(gamma).toHaveAttribute("aria-invalid","true");
  expect(gamma).toHaveAccessibleDescription(/0–3.*0.05/);
  await user.keyboard("{Enter}");
  expect(gamma).toHaveFocus();
  await user.keyboard("{Escape}");
  expect(gamma).toHaveValue(1);
  type(gamma,"4");
  await user.tab();
  expect(gamma).toHaveValue(1);
  expect(write).not.toHaveBeenCalled();
  await user.click(gamma);
  type(gamma,"1.25");
  await user.keyboard("{Enter}");
  expect(screen.getByRole("slider",{name:"Midtones"})).toHaveValue("1.25");
  await user.click(screen.getByRole("button",{name:/Reset · Midtones/}));
  expect(write.mock.calls).toEqual([["gamma",1.25],["gamma",1]]);
});

it("allows a single automatic dimension, then reveals positioning only for a fill crop",async()=>{
  const user=userEvent.setup();
  const write=edit("resize");
  expect(radio("Fill")).toBeDisabled();
  expect(screen.queryByRole("radiogroup",{name:"Position"})).toBeNull();
  type(number("Width"),"0");
  fireEvent.blur(number("Width"));
  expect(write).not.toHaveBeenCalled();
  type(number("Height"),"150");
  fireEvent.blur(number("Height"));
  await user.click(radio("Fill"));
  expect(radio("Center")).toBeChecked();
  await user.click(radio("Top-right"));
  await user.keyboard("{ArrowDown}");
  expect(radio("Right")).toHaveFocus();
  type(number("Height"),"0");
  fireEvent.blur(number("Height"));
  expect(number("Height")).toHaveValue(150);
  expect(write.mock.calls).toEqual([["height",150],["fit","fill"],["gravity","top-right"],["gravity","right"]]);
});

it("reflects an unanchored crop and removes position choices once an explicit offset takes over",()=>{
  edit("crop",{width:80,height:60,x:0,y:0});
  fireEvent.click(screen.getByText(/More settings/));
  expect(radio("Top-left")).toBeChecked();
  type(number("Left"),"4");
  fireEvent.blur(number("Left"));
  expect(screen.queryByRole("radiogroup",{name:"Position"})).toBeNull();
  type(number("Width"),"0");
  fireEvent.blur(number("Width"));
  expect(number("Width")).toHaveValue(80);
});

it("shows the only available choice immediately and preserves numeric wire types",()=>{
  const write=edit("upscale");
  expect(screen.queryByText(/More settings/)).toBeNull();
  expect(radio("2×")).toBeChecked();
  fireEvent.click(radio("4×"));
  expect(write).toHaveBeenCalledWith("scale",4);
});

it("does not expose machine values for face extent presets",()=>{
  const write=edit("face_swap");
  fireEvent.click(radio("Face, skin and hair colour"));
  expect(write).toHaveBeenCalledWith("extent","full_look");
});

it("shows the number of overrides in collapsed options and accepts automatic or explicit frame counts",()=>{
  const write=edit("image_to_video");
  const summary=screen.getByText(/More settings/);
  fireEvent.click(summary);
  const frames=number("Number of frames");
  for(const value of ["8","9","0"]){
    type(frames,value);
    fireEvent.blur(frames);
    if(value==="9") expect(summary).toHaveTextContent("Modified · 1");
  }
  expect(summary).not.toHaveTextContent("Modified");
  expect(write.mock.calls).toEqual([["frames",9],["frames",0]]);
});
