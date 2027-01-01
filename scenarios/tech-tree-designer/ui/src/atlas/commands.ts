import {i18n} from '../i18n'
import {strings} from '../consts/strings'
import {Bookmark, BookOpen, Clock3, Globe, Lightbulb, NotebookPen, Settings, Signpost, UsersRound, GitPullRequest, Activity, FileCode2, type LucideIcon} from 'lucide-react'
type CommandItem = [string,LucideIcon,string,string?]
export const actions = ():CommandItem[] => [
  [i18n.t(strings.atlas.workspace.captureAThought), NotebookPen, 'capture'],
  [i18n.t(strings.atlas.workspace.knowledge),Lightbulb,'knowledge'],
  [i18n.t(strings.atlas.workspace.digest),Activity,'knowledge','digest'],
  [i18n.t(strings.atlas.workspace.routes),Signpost,'routes'],
  [i18n.t(strings.atlas.workspace.contributors),UsersRound,'briefs'],
  [i18n.t(strings.atlas.workspace.proposals),GitPullRequest,'proposals'],
  [i18n.t(strings.atlas.workspace.proof), FileCode2, 'proof'],
  [i18n.t(strings.atlas.workspace.assessment),GitPullRequest,'assessment'],
  [i18n.t(strings.atlas.workspace.worlds),Globe,'worlds'],
  [i18n.t(strings.atlas.workspace.history),Clock3,'history'],
  [i18n.t(strings.atlas.workspace.saved),Bookmark,'saved'],
  [i18n.t(strings.atlas.workspace.settings),Settings,'settings'],
  [i18n.t(strings.atlas.workspace.help),BookOpen,'help']
]
