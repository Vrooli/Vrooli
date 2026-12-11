import type { ReactNode } from "react";
import {
  AppShell,
  type AppShellNavItem,
} from "../components/AppShell/versions/2.1.5/AppShell";
import {
  BottomNav,
  type BottomNavItem,
} from "../components/BottomNav/versions/1.5.7/BottomNav";
import { CollectionList } from "../components/CollectionList/versions/1.3.11/CollectionList";
import { SearchResults } from "../components/SearchResults/versions/1.0.11/SearchResults";
import { Tabs } from "../components/Tabs/versions/1.3.9/Tabs";
import { VirtualList } from "../components/VirtualList/versions/1.3.8/VirtualList";
import type {
  ContractCollectionItems,
  ContractItemCount,
  ContractItems,
} from "./generated-contract-limits";
import type { ContractedComponent } from "./public-contract-types";

const icon: ReactNode = null;
const navItems = [
  { id: "home", label: "Home", href: "/", icon },
  { id: "search", label: "Search", href: "/search", icon },
  { id: "saved", label: "Saved", href: "/saved", icon },
  { id: "profile", label: "Profile", href: "/profile", icon },
] satisfies readonly AppShellNavItem[];

// Valid source literal and dynamic arrays remain usable.
const validShell = (
  <AppShell brand="Demo" items={navItems}>
    <main />
  </AppShell>
);
const dynamicBottomItems: BottomNavItem[] = navItems;
const validDynamicBottomNav = (
  <BottomNav label="Primary" items={dynamicBottomItems} />
);
const ContractedCollection =
  null as unknown as ContractedComponent<
    typeof CollectionList,
    "react-component-library:CollectionList@1.3.11",
    "items"
  >;
const validCollection = (
  <ContractedCollection items={[{ id: "a", title: "Alpha" }]} label="Items" />
);
const validCollectionAction = (
  <ContractedCollection
    items={[{ id: "a", title: "Alpha" }]}
    label="Items"
    actions={[{
      id: "open",
      label: "Open",
      onSelect: (rows) => {
        const first = rows[0];
        if (first) {
          const stableId: string = first.id;
          void stableId;
        }
      },
    }]}
  />
);
const ContractedTabs =
  null as unknown as ContractedComponent<
    typeof Tabs,
    "react-component-library:Tabs@1.3.9",
    "items"
  >;
const validTabChange = (
  <ContractedTabs
    items={[{ id: "home", label: "Home" }]}
    onChange={(id: string) => {
      const selectedId: string = id;
      void selectedId;
    }}
  />
);
const unknownItems: unknown[] = [];
const incompleteCollectionItems: { title: string }[] = [
  { title: "No stable id" },
];

const sixBottomItems = [
  { id: "1", label: "One", icon },
  { id: "2", label: "Two", icon },
  { id: "3", label: "Three", icon },
  { id: "4", label: "Four", icon },
  { id: "5", label: "Five", icon },
  { id: "6", label: "Six", icon },
] as const;
// @ts-expect-error Six source-literal items exceed BottomNav@1.5.7's maximum of five.
const tooManyBottomItems = <BottomNav label="Primary" items={sixBottomItems} />;
const missingIdItems = [{ label: "No id", icon }] as const;
const malformedBottomItem = (
  // @ts-expect-error BottomNav's required stable id field cannot be omitted.
  <BottomNav label="Primary" items={missingIdItems} />
);
// @ts-expect-error Unknown dynamic data does not satisfy BottomNav's stable item shape.
const unknownBottomItems = <BottomNav label="Primary" items={unknownItems} />;
// A generic component's erased item type intentionally receives only count
// validation; its shape cannot be inferred from the public component type.
const genericCollectionWithoutInferredShape = (
  <ContractedCollection items={incompleteCollectionItems} label="Items" />
);
const multipleShellChildren = [<main key="a" />, <aside key="b" />] as const;
const tooManyShellChildren = (
  // @ts-expect-error AppShell's one direct composition slot excludes a child array.
  <AppShell brand="Demo" items={navItems} children={multipleShellChildren} />
);
type Repeat<
  Item,
  Count extends number,
  Items extends Item[] = [],
> = Items["length"] extends Count
  ? Items
  : Repeat<Item, Count, [...Items, Item]>;
type ThirteenOptions = Repeat<{ value: string; label: string }, 13>;
export type CollectionLimitRejectsThirteen = ContractCollectionItems<
  "react-component-library:AsyncOptionsField@1.0.13",
  "initialOptions",
  ThirteenOptions
>;
type MustBeNever<Value extends never> = Value;
export type CollectionMaximumIsContractDerived =
  MustBeNever<CollectionLimitRejectsThirteen>;
type ThirtyOneNavItems = Repeat<AppShellNavItem, 31>;
export type AppShellMaximumIsContractDerived = MustBeNever<
  ContractItems<"react-component-library:AppShell@2.1.5", ThirtyOneNavItems>
>;

// The public facade must stay usable for components whose items are not
// objects of a known shape. SearchResults takes string items; VirtualList is
// generic (its type parameter is erased to unknown by withClassName). Both are
// the real components, wrapped exactly as the package build wraps them.
declare const ContractedSearchResults: ContractedComponent<
  typeof SearchResults,
  "react-component-library:SearchResults@1.0.11",
  "items"
>;
declare const ContractedVirtualList: ContractedComponent<
  typeof VirtualList,
  "react-component-library:VirtualList@1.3.8",
  "items"
>;
const stringItems = ["alpha", "beta", "gamma"] as const;
const dynamicStrings: string[] = ["alpha"];
const numbers = [1, 2, 3] as const;
const validStringResults = (
  <ContractedSearchResults query="a" items={stringItems} />
);
const validDynamicStringResults = (
  <ContractedSearchResults query="a" items={dynamicStrings} />
);
const numberResults = (
  // @ts-expect-error String items stay strings: numbers are not search results.
  <ContractedSearchResults query="a" items={numbers} />
);
type FortyOneStrings = Repeat<string, 41>;
export type StringItemMaximumIsContractDerived = MustBeNever<
  ContractItems<"react-component-library:SearchResults@1.0.11", FortyOneStrings>
>;
const messages = [{ id: "m1", body: "Hello" }];
const renderMessage = (item: unknown) => <p>{String((item as { id: string }).id)}</p>;
const validGenericList = (
  <ContractedVirtualList items={messages} renderItem={renderMessage} />
);
const validOptionalItems = <ContractedVirtualList renderItem={renderMessage} />;
// Items of unknown type carry no field requirements: messages have no `title`.
const dynamicMessages: { id: string; body: string }[] = messages;
const validDynamicGenericList = (
  <ContractedVirtualList items={dynamicMessages} renderItem={renderMessage} />
);
// The count limit alone still applies to items of unknown type.
export type UnknownItemMaximumIsContractDerived = MustBeNever<
  ContractItemCount<
    "react-component-library:AppShell@2.1.5",
    Repeat<unknown, 31>
  >
>;
const notAList = (
  // @ts-expect-error The collection must still be an array.
  <ContractedVirtualList items="oops" renderItem={renderMessage} />
);

void [
  validShell,
  validDynamicBottomNav,
  validCollection,
  validCollectionAction,
  validTabChange,
  tooManyBottomItems,
  malformedBottomItem,
  unknownBottomItems,
  genericCollectionWithoutInferredShape,
  tooManyShellChildren,
  validStringResults,
  validDynamicStringResults,
  numberResults,
  validGenericList,
  validOptionalItems,
  validDynamicGenericList,
  notAList,
];
