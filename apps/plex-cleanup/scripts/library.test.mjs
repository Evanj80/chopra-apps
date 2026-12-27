import assert from "node:assert/strict";
import {libraryOrder} from "../src/library.ts";
const rows=[
 {title:"unknown"},
 {title:"older",plays:2,importedAt:"2020-01-01"},
 {title:"missing",plays:0},
 {title:"new",plays:0,importedAt:"2025-01-01"},
 {title:"old",plays:0,importedAt:"2024-01-01"},
];
const order=key=>[...rows].sort((a,b)=>libraryOrder(a,b,key)).map(x=>x.title);
assert.deepEqual(order("least"),["old","new","missing","older","unknown"]);
assert.deepEqual(order("earliest"),["older","old","new","missing","unknown"]);
