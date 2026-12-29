/* eslint-disable react-refresh/only-export-components */
import {createContext,useContext,useLayoutEffect,useMemo,useRef,type ReactNode} from "react";
import type {ChatAccess} from "../../api/chat";
const Context=createContext<ChatAccess|undefined>(undefined);
export const useChatAccess=()=>useContext(Context);
export function ChatAccountProvider({account,children}:{account?:{id:string;realm:string;token:string;expires:number};children:ReactNode}){
 const actor=account?JSON.stringify([account.realm,account.id]):"legacy";
 const controller=useMemo(()=>new AbortController(),[actor]);
 // The old account's requests end once the new account is on screen, not while a
 // render that may never be shown is under way.
 const committed=useRef(controller);
 useLayoutEffect(()=>{
  if(committed.current===controller)return;
  committed.current.abort();
  committed.current=controller;
 },[controller]);
 const access=useMemo<ChatAccess>(()=>({actor,signal:controller.signal,...(account?{account:{token:account.token,expires:account.expires}}:{})}),[actor,controller,account]);
 return <Context.Provider value={access}>{children}</Context.Provider>;
}
