import type {NodeKind, Tile, World, Document} from './model'
// Reproducible stress cohort. Never returned by the workspace or merged
// with the operator's records. IDs encode the artificial placement.
export const benchmark: World = {id:'scale',name:'Scale study',description:'200,000 generated apps · read only',revision:1,documentCount:202220}
const groups=[
  [
    "Education",
    "Schools,Remote labs,Universities,Tutoring,Curriculum,Assessment,Research,Credentials,Libraries,Admissions"
  ],
  [
    "Healthcare",
    "Clinics,Pharmacy,Diagnostics,Imaging,Rehabilitation,Public health,Surgery,Dentistry,Nursing,Telehealth"
  ],
  [
    "Energy",
    "Solar,Wind,Nuclear,Grid,Storage,Geothermal,Hydro,Trading,Fuels,Metering"
  ],
  [
    "Transport",
    "Rail,Transit,Roads,Ferries,Aviation,Cycling,Freight,Parking,Traffic,Ports"
  ],
  [
    "Agriculture",
    "Crops,Soil,Forestry,Fisheries,Irrigation,Livestock,Harvest,Seeds,Equipment,Weather"
  ],
  [
    "Manufacturing",
    "Robotics,Assembly,Materials,Electronics,Fabrication,Inspection,Packaging,Textiles,Chemicals,Tooling"
  ],
  [
    "Finance",
    "Payments,Banking,Insurance,Credit,Accounting,Markets,Tax,Payroll,Treasury,Audit"
  ],
  [
    "Communications",
    "Networks,Messaging,Telephony,Radio,Satellites,Broadcast,Internet,Spectrum,Mail,Conferencing"
  ],
  [
    "Computing",
    "Devices,Agents,Runtime,Storage,Web tools,Databases,Compilers,Identity,Simulation,Observability"
  ],
  [
    "Government",
    "Census,Elections,Justice,Permits,Diplomacy,Policy,Benefits,Records,Procurement,Legislation"
  ],
  [
    "Construction",
    "Structures,Plumbing,Electrical,Surveying,Planning,Design,Materials,Demolition,Sites,Maintenance"
  ],
  [
    "Commerce",
    "Retail,Wholesale,Stores,Inventory,Pricing,Returns,Auctions,Fulfillment,Loyalty,Merchants"
  ],
  [
    "Environment",
    "Oceans,Air quality,Waste,Water,Recycling,Climate,Wildlife,Restoration,Emissions,Conservation"
  ],
  [
    "Science",
    "Physics,Chemistry,Biology,Mathematics,Astronomy,Geology,Ecology,Genetics,Optics,Archaeology"
  ],
  [
    "Culture",
    "Music,Film,Games,Publishing,Museums,Theatre,Art,Design,Events,Archives"
  ],
  [
    "Food systems",
    "Depots,Reservations,Routes,Restaurants,Meals,Food safety,Distribution,Processing,Markets,Cold chain"
  ],
  [
    "Community",
    "Housing,Caregiving,Shelters,Volunteering,Neighborhoods,Childcare,Clubs,Support,Accessibility,Advocacy"
  ],
  [
    "Business",
    "Sales,Strategy,Recruiting,Operations,Training,Contracts,Marketing,Projects,Consulting,Support"
  ],
  [
    "Public safety",
    "Fire,Rescue,Dispatch,Floods,Evacuation,Warnings,Recovery,Response,Shelters,Hazards"
  ],
  [
    "Travel",
    "Hotels,Booking,Destinations,Itineraries,Tours,Visas,Rentals,Passes,Guides,Attractions"
  ]
] as const
const functions = ['Scheduling','Access','Allocation','Monitoring','Reporting','Forecasting','Coordination','Maintenance','Quality','Planning']
const roles = 'Team,Regional,Local,Mobile,Independent,Shared,Private,Public,Group,Remote,Personal,Partner,Field,Station,Central,Operator,Offline,Live,Multi-site,Centralized'.split(',')
const tasks = 'planner,simulator,registry,tracker,console,reviewer,desk,notifier,inspector,assistant'.split(',')
export async function stressCut(signal?: AbortSignal) {
  const docs:Document[]=[]
  const add=(kind:NodeKind, name:string, parent:string, order:number)=>{
    const id = String(1 + docs.length)
    const data: Tile = {id,kind,name,parent,order}
    docs.push({id,kind:'tile',data})
    return id
  }
  for (const [s,[name,domains]] of groups.entries()) {
    if(signal?.aborted) throw new Error('Cancelled')
    const sector=add('sector',name,'',s)
    domains.split(',').forEach((d,j)=>{
      const domain=add('domain',d,sector,j)
      functions.forEach((capability,k)=>{
        const cap=add('capability',s===0&&j===1&&k===1?'Seat handoff':capability,domain,k)
        const n=100+((s*7)%20-9.5)*4+((j*7+s)%10-4.5)*6+((k*3+j)%10-4.5)*4
        for(let i=0;i<n;i++) add('app',`${roles[Math.floor(i/10)]} ${tasks[i%10]}`,cap,i)
      })
    })
    await new Promise(resolve=>setTimeout(resolve,0))
  }
  return {world:benchmark,docs}
}
