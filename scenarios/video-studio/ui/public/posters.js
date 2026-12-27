window.posterHTML = (index) =>
  `<img src="study-${Number(index)}.webp" alt="${registry.Styles[index][0]} poster" style="display:block;width:100%;aspect-ratio:16/9;object-fit:contain">`;
