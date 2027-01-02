export function transform(code,id){
 if(id.endsWith('/src/api/snippets.ts'))return code.replace('export async function listSnippets(): Promise<SnippetDTO[]> {','$& return [];')
 if(!id.endsWith('/src/api/conversation.ts'))return
 return code.replace('const resp = await conversationClient.get({','return window.sample.page(opts); const resp = await conversationClient.get({')
 .replace('const response = await conversationClient.search({','return window.sample.search(query,options); const response = await conversationClient.search({')
 .replace(/export async function getConversationRange\([^\n]+ \{/, '$& return window.sample.page({sinceSequence:fromSequence-1,limit:toSequence-fromSequence+1});')
 .replace(/export async function resolveConversationEvents\([^\n]+ \{/, '$& return {events:window.sample.events.filter(e=>eventIds.includes(e.id))};')
 }
