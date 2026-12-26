import { describe, expect, it } from "vitest";
import { applyLight } from "./light";

describe("The Studio Light preview",()=>{
  function adjust(values:Record<string,number>) {
    const original = new Uint8ClampedArray([255,200,150,255,110,140,150,54]);
    const result = new Uint8ClampedArray(original.length);
    applyLight(original,result,values);
    return Array.from(result);
  }
  it("saturates around lightness, keeping already saturated colours and alpha",()=>{
    expect(adjust({saturation:35})).toEqual([255,200,150,255,103,144,157,54]);
    expect(adjust({saturation:-100})).toEqual([203,203,203,255,130,130,130,54]);
  });
  it("rotates hues in both directions preserving lightness",()=>{
    expect(adjust({hue:120})).toEqual([150,255,200,255,150,110,140,54]);
    expect(adjust({hue:-120})).toEqual([200,150,255,255,140,150,110,54]);
  });
  it("rounds and clamps each channel between adjustments",()=>{
    expect(adjust({brightness:18,contrast:24,gamma:1.5})).toEqual([255,255,230,255,191,220,230,54]);
  });
});

it("rotates green through cyan while preserving grayscale and alpha",()=>{
  const source=Uint8ClampedArray.of(0,240,0,255,83,83,83,16);
  const target=new Uint8ClampedArray(source.length);
  applyLight(source,target,{hue:60});
  expect(Array.from(target)).toEqual([0,240,240,255,83,83,83,16]);
});

