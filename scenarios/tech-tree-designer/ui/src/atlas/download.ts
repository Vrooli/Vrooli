export function download(name:string, value:unknown) {
  const source=URL.createObjectURL(new Blob([JSON.stringify(value,null,2)],{type:'application/json'}))
  const link=document.createElement('a')
  link.download=name+'.json'
  link.href=source
  link.click()
  setTimeout(()=> URL.revokeObjectURL(source),1000)
}
