// Apply the same order and 8-bit rounding as ops.Adjust to the screen-sized
// preview. Preserve alpha. Prepare one channel table per slider position.
export function applyLight(input:Uint8ClampedArray, output:Uint8ClampedArray, params: Record<string,unknown>) {
  const shift = Number(params.brightness || 0)*255/100;
  const contrast = Number(params.contrast || 0)/100;
  const slope = contrast <= 0 ? 1+contrast : 1/Math.max(.001,1-contrast);
  const power = 1/(Number(params.gamma)||1);
  const saturation = Number(params.saturation||0)/100;
  const hue = Number(params.hue||0)/60;
  const table = new Uint8Array(256);
  const clamp = (value:number)=>Math.min(255, Math.max(0,Math.round(value)));
  for (let i=0;i<table.length;i++) {
    const value = clamp(127.5 + (clamp(i+shift)-127.5)*slope);
    table[i] = clamp(255 * Math.pow(value/255,power));
  }
  for (let i=0;i<input.length;i+=4) {
    let r=table[input[i]??0]??0, g=table[input[i+1]??0]??0, b=table[input[i+2]??0]??0;
    if (saturation) {
      const high=Math.max(r,g,b), low=Math.min(r,g,b);
      const l=(high+low)/2;
      // Scale chroma about HSL lightness until the first channel clips.
      const gain=Math.min(1+saturation,2*Math.min(l,255-l)/Math.max(1,high-low));
      r=Math.round(l+(r-l)*gain);
      g=Math.round(l+(g-l)*gain);
      b=Math.round(l+(b-l)*gain);
    }
    if (hue) {
      const high=Math.max(r,g,b), low=Math.min(r,g,b);
      const d=high-low;
      if (d) {
        const start=r===high ? (g-b)/d : g===high ? 2+(b-r)/d : 4+(r-g)/d;
        const h=(start+hue+12)%6;
        const mid=Math.round(low+d*(1-Math.abs(h%2-1)));
        r=h<1||h>=5 ? high : h<2||h>=4 ? mid : low;
        g=h<1||h>=3&&h<4 ? mid : h<3 ? high : low;
        b=h<2 ? low : h<3||h>=5 ? mid : high;
      }
    }
    output[i]=r;
    output[i+1]=g;
    output[i+2]=b;
    output[i+3]=input[i+3]??0;
  }
}
