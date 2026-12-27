type Title = {title:string; plays?:number; importedAt?:string; addedAt?:string;viewerCount?:number}
function ascending(a?:number,b?:number){
 return a===undefined ? (b===undefined?0:1) : b===undefined?-1:a-b
}
function stamp(s?:string){return s?Date.parse(s):undefined}
export function libraryOrder(a:Title,b:Title,sort:string){
 const imported=ascending(stamp(a.importedAt),stamp(b.importedAt))
 const plays=ascending(a.plays,b.plays)
 const order=sort==="least"?plays||imported:sort==="earliest"?imported||plays:sort==="viewers"?ascending(a.viewerCount,b.viewerCount)||plays:ascending(stamp(a.addedAt),stamp(b.addedAt))
 return order||a.title.localeCompare(b.title)
}
