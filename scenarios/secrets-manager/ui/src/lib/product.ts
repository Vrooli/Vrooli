import name from "../../../name.txt?raw";
export const productName = name.trim();
export const privateService = !!document.querySelector('meta[name="private-vault"]');
