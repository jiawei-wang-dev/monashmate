"use client";

import { departmentLabel } from "@/lib/department-label";
import { useCallback,useEffect,useRef,useState } from "react";
import { askQuestion,checkHealth,deleteSession,forgetMemory,listSessions,myMemories,rememberForMe,conversationPage,submitFeedback,submitImplicitFeedback,type ChatResult,type DeptRoute,type SessionSummary,type User,type UserMemoryItem } from "@/lib/api";
import Icon from "./Icon"; import styles from "./Chat.module.css";
interface Message { role:"user"|"assistant";content:string;citations?:ChatResult["citations"];error?:boolean;query?:string;rated?:"up"|"down";route?:DeptRoute|null;meta?:Pick<ChatResult,"confidence"|"intent_type"|"verification"|"retrieved_count"> }
const SUGGESTIONS=["Who should I contact in a campus emergency?","How do I book student counselling?","What should I do before moving out of residence?","How do I prepare for a graduate research milestone?"];
function makeSessionId(){return typeof crypto!=="undefined"&&crypto.randomUUID?crypto.randomUUID():Date.now().toString()}
export default function Chat({user,onLogout}:{user:User;onLogout:()=>void}){
 const [messages,setMessages]=useState<Message[]>([]),[input,setInput]=useState(""),[busy,setBusy]=useState(false),[online,setOnline]=useState<boolean|null>(null);
 const [sessionId,setSessionId]=useState<string|null>(null),[sessions,setSessions]=useState<SessionSummary[]>([]),[activeSession,setActiveSession]=useState<string|null>(null),[sidebarOpen,setSidebarOpen]=useState(true);
 const [memoryOpen,setMemoryOpen]=useState(false),[memories,setMemories]=useState<UserMemoryItem[]>([]),[memoryKey,setMemoryKey]=useState("answer_style"),[memoryValue,setMemoryValue]=useState("Concise answers with bullet points"),[memoryBusy,setMemoryBusy]=useState(false);
 const [olderCursor,setOlderCursor]=useState(0);
 const [loadingOlder,setLoadingOlder]=useState(false);
 const [historyNotice,setHistoryNotice]=useState("");
 const skipHistoryScroll=useRef(false);
 const historyRequest=useRef(0);
 const listRef=useRef<HTMLDivElement>(null),latestUnratedRef=useRef<{query:string;answer:string}|null>(null);
 const welcome=`Hi ${user.name}. Ask about a campus policy, process or deadline, then check the sources behind the answer.`;
 useEffect(()=>{checkHealth().then(setOnline)},[]);useEffect(()=>{setMessages([{role:"assistant",content:welcome}])},[user.id,welcome]);useEffect(()=>{if(skipHistoryScroll.current){skipHistoryScroll.current=false;return;}listRef.current?.scrollTo({top:listRef.current.scrollHeight,behavior:"smooth"})},[messages,busy]);
 const refreshSessions=useCallback(()=>listSessions().then(setSessions).catch(()=>undefined),[]);useEffect(()=>{refreshSessions()},[refreshSessions]);
 const loadMemories=useCallback(()=>myMemories().then(setMemories).catch(()=>undefined),[]);useEffect(()=>{if(memoryOpen)loadMemories()},[memoryOpen,loadMemories]);
 const startNewChat=useCallback(()=>{historyRequest.current++;setOlderCursor(0);setHistoryNotice("");setSessionId(makeSessionId());setActiveSession(null);setMessages([{role:"assistant",content:welcome}])},[welcome]);
 const loadSession=useCallback(async(sid:string)=>{
   const version=++historyRequest.current;
   try {
     const page=await conversationPage(sid);
     if(version!==historyRequest.current)return;
     setSessionId(sid);setActiveSession(sid);
     setOlderCursor(page.has_more?page.next_before:0);
     setHistoryNotice("History is kept for " + Math.round(page.retention_seconds/3600) + " hours after activity, up to " + page.max_messages + " messages.");
     setMessages(page.messages.length?page.messages as Message[]:[{role:"assistant",content:welcome}]);
   } catch(error) {
     if(version===historyRequest.current)setHistoryNotice(error instanceof Error?error.message:"History unavailable");
   }
 },[welcome]);
 async function loadOlder(){
   if(!sessionId||!olderCursor||loadingOlder)return;
   const version=historyRequest.current;
   setLoadingOlder(true);
   try {
     const page=await conversationPage(sessionId,olderCursor);
     if(version!==historyRequest.current)return;
     skipHistoryScroll.current=true;
     setMessages(current=>[...page.messages as Message[],...current]);
     setOlderCursor(page.has_more?page.next_before:0);
   } catch(error) {
     if(version===historyRequest.current)setHistoryNotice(error instanceof Error?error.message:"History unavailable");
   } finally {setLoadingOlder(false)}
 }

 const removeSession=useCallback(async(sid:string)=>{try{await deleteSession(sid)}catch{}setSessions(s=>s.filter(x=>x.session_id!==sid));if(sid===sessionId)startNewChat()},[sessionId,startNewChat]);
 const send=useCallback(async(forced?:string)=>{const query=(forced??input).trim();if(!query||busy)return;const sid=sessionId??makeSessionId();setMessages(m=>[...m,{role:"user",content:query}]);setInput("");setBusy(true);try{const r=await askQuestion({query,session_id:sid,dept_ids:null});const finalSid=r.session_id||sid;setSessionId(finalSid);setActiveSession(finalSid);setMessages(m=>[...m,{role:"assistant",content:r.answer,citations:r.citations,query,route:r.route,meta:{confidence:r.confidence,intent_type:r.intent_type,verification:r.verification,retrieved_count:r.retrieved_count}}]);latestUnratedRef.current={query,answer:r.answer};refreshSessions()}catch(e){setMessages(m=>[...m,{role:"assistant",content:`Could not send your question: ${e instanceof Error?e.message:String(e)}`,error:true}])}finally{setBusy(false)}},[input,busy,sessionId,refreshSessions]);
 const rate=useCallback(async(i:number,signal:"up"|"down")=>{const msg=messages[i];if(!msg||msg.role!=="assistant"||msg.rated||!msg.query)return;setMessages(m=>m.map((x,j)=>j===i?{...x,rated:signal}:x));latestUnratedRef.current=null;try{await submitFeedback({session_id:sessionId||"",query:msg.query,answer:msg.content,signal})}catch{}},[messages,sessionId]);
 const copyAnswer=useCallback(async(m:Message)=>{await navigator.clipboard.writeText(m.content);if(sessionId&&m.query)submitImplicitFeedback({session_id:sessionId,signal:"copy",query:m.query,answer:m.content}).catch(()=>undefined)},[sessionId]);
 useEffect(()=>()=>{const p=latestUnratedRef.current;if(sessionId&&p)submitImplicitFeedback({session_id:sessionId,signal:"abandon",query:p.query,answer:p.answer}).catch(()=>undefined)},[sessionId]);
 async function addMemory(){if(!memoryKey.trim()||!memoryValue.trim())return;setMemoryBusy(true);try{await rememberForMe({key:memoryKey.trim(),value:memoryValue.trim(),category:"preference",consent:true});await loadMemories()}finally{setMemoryBusy(false)}}
 async function removeMemory(id:string){await forgetMemory(id);await loadMemories()}
 const [showAllConversations, setShowAllConversations] = useState(false);
 const englishPreview = process.env.NEXT_PUBLIC_MONASHMATE_DEMO === "true";
 const visibleSessions = englishPreview && !showAllConversations
   ? sessions.filter(session => !/\p{Script=Han}/u.test(session.title ?? ""))
   : sessions;
 const hasHiddenConversations = englishPreview && sessions.some(session => /\p{Script=Han}/u.test(session.title ?? ""));
 const hasConversation=messages.some(m=>m.role==="user");
 return <div className={styles.app}>
  <aside className={`${styles.sidebar} ${sidebarOpen?"":styles.sidebarClosed}`}>
   <div className={styles.sideBrand}><span>M</span><div><b>MonashMate</b><small>TRUSTED QA</small></div></div>
   <button className={styles.newChatBtn} onClick={startNewChat}><Icon name="plus" size={17}/>New conversation</button>
   <div className={styles.sidebarBody}><div className={styles.sectionTitle}>Recent conversations <em>{visibleSessions.length}</em></div>{visibleSessions.length===0&&<div className={styles.empty}>Your conversations will appear here.</div>}{visibleSessions.map(s=><div key={s.session_id} className={`${styles.sessionItem} ${activeSession===s.session_id?styles.sessionActive:""}`} onClick={()=>loadSession(s.session_id)}><Icon name="chat" size={14}/><span className={styles.sessionTitle}>{s.title||"New conversation"}</span><button onClick={e=>{e.stopPropagation();removeSession(s.session_id)}}><Icon name="trash" size={13}/></button></div>)}{hasHiddenConversations && <button className={styles.historyToggle} onClick={() => setShowAllConversations(value => !value)}>{showAllConversations ? "Show English preview history" : "Show all past conversations"}</button>}</div>
   <button className={styles.memoryEntry} onClick={()=>setMemoryOpen(true)}><span><Icon name="memory" size={17}/></span><div><b>My preferences</b><small>Manage saved preferences</small></div><Icon name="arrow" size={14}/></button>
   <div className={styles.sideUser}><div>{user.name.slice(0,1)}</div><span><b>{user.name}</b><small>Student · {user.id}</small></span><button onClick={onLogout}><Icon name="logout" size={15}/></button></div>
  </aside>
  <section className={styles.main}>
   <header className={styles.header}><div className={styles.left}><button className={styles.collapseBtn} onClick={()=>setSidebarOpen(v=>!v)}><Icon name="menu" size={18}/></button><div><b>Campus policy assistant</b><small>Answers with policy sources</small></div></div><div className={styles.right}><span className={`${styles.status} ${online?styles.ok:online===false?styles.err:""}`}><i/>{online===null?"Connecting":online?"Connected":"Service unavailable"}</span></div></header>
   <main className={`${styles.chat} ${!hasConversation?styles.chatEmpty:""}`} ref={listRef}>
    {!hasConversation&&<div className={styles.welcome}><div className={styles.welcomeMark}><Icon name="spark" size={25}/></div><h1>How can we help you today?</h1><p>{welcome}</p><div className={styles.suggestions}>{SUGGESTIONS.map((s)=><button key={s} onClick={()=>send(s)}><span>{s}</span><Icon name="arrow" size={14}/></button>)}</div></div>}
    {historyNotice && <p role="status">{historyNotice}</p>}
    {olderCursor>0 && <button type="button" disabled={loadingOlder||busy} onClick={()=>void loadOlder()}>{loadingOlder?"Loading…":"Load earlier messages"}</button>}
    {hasConversation&&messages.map((m,i)=><article key={i} className={`${styles.msgRow} ${m.role==="user"?styles.userRow:styles.assistantRow}`}><div className={styles.roleAvatar}>{m.role==="user"?"You":<Icon name="spark" size={17}/>}</div><div className={`${styles.msg} ${m.error?styles.errorText:""}`}><div className={styles.msgHead}><b>{m.role==="user"?"You":"MonashMate"}</b>{m.meta&&<span className={m.meta.verification?.passed?styles.verified:styles.warning}><Icon name="shield" size={13}/>{m.meta.verification?.passed?`Verified ${Math.round((m.meta.verification.score||0)*100)}%`:"Review needed"}</span>}</div><div className={styles.content}>{m.content}</div>
     {m.meta&&<div className={styles.reasoning}><span><Icon name="search" size={13}/>Retrieved {m.meta.retrieved_count} sources</span><span><Icon name="agent" size={13}/>{m.meta.intent_type}</span><span><Icon name="activity" size={13}/>Confidence {Math.round((m.meta.confidence||0)*100)}%</span></div>}
     {m.route?.dept_ids?.length?<div className={styles.route}><Icon name="building" size={14}/><span>Department</span><b>{m.route.dept_ids.map((id, index) => departmentLabel(id, m.route?.dept_names[index])).join(", ")}</b></div>:null}
     {m.citations?.length?<details className={styles.citations}><summary><Icon name="file" size={14}/>View {m.citations.length} {m.citations.length === 1 ? "policy source" : "policy sources"} <Icon name="arrow" size={13}/></summary><div>{m.citations.map((c,j)=><div key={`${c.doc_id}-${j}`} className={styles.cite}><span>{j+1}</span><div><b>{c.source_url && /^https:\/\/(?:[a-z0-9-]+\.)*monash\.edu(?:\/|$)/i.test(c.source_url) ? <a href={c.source_url} target="_blank" rel="noopener noreferrer">{c.doc_title||c.doc_id}</a> : (c.doc_title||c.doc_id)}</b><small>{c.section_path?.join(" / ")||`Section #${c.chunk_index}`}</small>{(c.campus_scope || c.reviewed_at || c.authority) && <small>{[c.authority, c.campus_scope, c.reviewed_at ? `Reviewed ${c.reviewed_at}` : ""].filter(Boolean).join(" · ")}</small>}<p>{c.snippet}</p></div></div>)}</div></details>:null}
     {m.role==="assistant"&&m.query&&!m.error&&<div className={styles.rating}><span>Was this answer helpful?</span><button className={m.rated==="up"?styles.ratedUp:""} onClick={()=>rate(i,"up")} disabled={!!m.rated}>Helpful</button><button onClick={()=>copyAnswer(m)}><Icon name="copy" size={13}/>Copy</button><button className={m.rated==="down"?styles.ratedDown:""} onClick={()=>rate(i,"down")} disabled={!!m.rated}>Needs improvement</button></div>}</div></article>)}
    {busy&&<div className={styles.thinking}><span className={styles.thinkingMark}><Icon name="spark" size={17}/></span><div><b>Finding relevant policies…</b><small>Checking sources</small><i><em/><em/><em/></i></div></div>}
   </main>
   <footer className={styles.composer}><div className={styles.composerBox}><textarea value={input} rows={1} placeholder="Ask about a campus policy, process or deadline…" onChange={e=>setInput(e.target.value)} onKeyDown={e=>{if(e.key==="Enter"&&!e.shiftKey){e.preventDefault();send()}}}/><button onClick={()=>send()} disabled={busy||!input.trim()}><Icon name="send" size={18}/></button></div><p>Use Shift + Enter for a new line.</p></footer>
  </section>
  {memoryOpen&&<div className={styles.modalBackdrop} onClick={()=>setMemoryOpen(false)}><section className={styles.memoryPanel} onClick={e=>e.stopPropagation()}><header><div><span>USER SEMANTIC MEMORY</span><h2>My preferences</h2><p>You can view or remove the preferences you choose to save.</p></div><button onClick={()=>setMemoryOpen(false)}>×</button></header><div className={styles.memoryForm}><input value={memoryKey} onChange={e=>setMemoryKey(e.target.value)} placeholder="Preference name"/><input value={memoryValue} onChange={e=>setMemoryValue(e.target.value)} placeholder="Preference value"/><button onClick={addMemory} disabled={memoryBusy}>{memoryBusy?"Saving…":"Save preference"}</button></div><div className={styles.memoryNotice}><Icon name="shield" size={15}/>Keep passwords, identity numbers and contact details out of saved preferences.</div><div className={styles.memoryList}>{memories.length===0?<div className={styles.memoryEmpty}><Icon name="memory" size={25}/><b>No saved preferences</b><small>You can save how you prefer answers to be written.</small></div>:memories.map(m=><div key={m._id}><span><Icon name="memory" size={15}/></span><div><b>{m.key}</b><p>{String(m.value)}</p><small>{m.category} · revision {m.revision||1}</small></div><button onClick={()=>removeMemory(m._id)}><Icon name="trash" size={14}/></button></div>)}</div></section></div>}
 </div>
}
