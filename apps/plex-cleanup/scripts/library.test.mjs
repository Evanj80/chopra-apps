import assert from "node:assert/strict";
import {libraryOrder,sixMonthsAgo} from "../src/library.ts";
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
assert.equal(sixMonthsAgo(new Date("2026-12-27T12:00Z")),Date.parse("2026-06-27T12:00Z"));
assert.equal(sixMonthsAgo(new Date("2024-08-31T12:00Z")),Date.parse("2024-02-29T12:00Z"));
