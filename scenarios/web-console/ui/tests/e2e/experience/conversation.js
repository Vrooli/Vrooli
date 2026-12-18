function fixture(sample){
 const {id,body,query}=sample
 const sessionId='archived-'+id,cursor={lastSeenSequence:3,lastListenedSequence:0}
 const events=body.map((text,i)=>({sessionId,id:'saved-'+i,sequence:i+1,role:i===0?'user':'assistant',source:'agent',text,speechParagraphs:[text],summarized:false,createdAt:new Date(Date.now()-(10-i)*60000).toISOString(),deliveryState:'received',ttsState:'idle',consumptionState:'seen'}))
 function search(query,options={}){
  const matches=events.filter(e=>(!options.role||options.role===e.role)&&e.text.toLowerCase().includes(query.toLowerCase())).map(e=>({...e,eventId:e.id,excerpt:e.text,ranges:[]}))
  return {matches,totalMatches:matches.length,hasMore:false,truncated:false,nextAfterSequence:0}
 }
 window.sample={sessionId,events,search,target:query?search(query).matches[0]:null,page:(opt={})=>({sessionId,events:events.filter(e=>e.sequence>(opt.sinceSequence||0)&&(!opt.beforeSequence||e.sequence<opt.beforeSequence)).slice(0,opt.limit||50),cursor,hasMore:false,totalCount:events.length,oldestSequence:1,newestSequence:events.length,capture:{state:'unknown',summary:'',reasonCode:''}})}
}
