const text = "A🙂B"
const start = text.indexOf("B")
if (start !== 3 || text.slice(start) !== "B") throw Error("wrong offset")
console.log(text.length, start, text.charCodeAt(2).toString(16))
