import type { Tool } from "../api/tools.generated";

const normalize = (text:string) => text.toLowerCase().normalize("NFKC").replace(/[\s_-]+/g," ").trim();

// A direct command must name a tool unambiguously. Descriptions can suggest
// tools, but cannot turn a sentence into an unintended edit.
export function findTools(tools:Tool[], query:string, tr:(text:string)=>string = text=>text) {
  const text=normalize(query);
  if (!text) return {matches:tools, direct:undefined};
  const words=text.split(" ");
  const ranked=tools.flatMap(tool=>{
    const names=[tool.id,tool.name,tr(tool.name),...(tool.aliases??[])].map(normalize);
    const details=normalize([tr(tool.line),tool.line,tool.summary,...names].join(" "));
    const score=names.includes(text) ? 3 : names.some(name=>name.startsWith(text)) ? 2 :
      words.every(word=>details.includes(word)) ? 1 : 0;
    return score ? [{tool,score}] : [];
  }).sort((a,b)=>b.score-a.score);
  return {
    matches:ranked.map(item=>item.tool),
    direct:ranked[0]?.score===3 && ranked[1]?.score!==3 ? ranked[0].tool : undefined,
  };
}
