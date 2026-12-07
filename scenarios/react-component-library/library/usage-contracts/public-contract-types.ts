import type { ComponentPropsWithRef, ElementType } from "react";
import type { ContractCollectionItems, ContractItemCount, ContractItems, UsageContractId } from "./generated-contract-limits";

type PropsOf<Component extends ElementType> = ComponentPropsWithRef<Component>;
/**
 * The element type the component declares for its collection property. It is
 * not narrowed to objects: a string collection keeps `string`, and a generic
 * component (whose parameter was erased to `unknown`) keeps `unknown`. The
 * contract validates explicit object items without inventing a source type.
 */
type CollectionItem<Props, Property extends PropertyKey> = Property extends keyof Props
  ? NonNullable<Props[Property]> extends readonly (infer Item)[]
    ? Exclude<Item, null | undefined>
    : never
  : never;
/** Object items carry the contract's field and count limits; items of unknown type carry the count limit only. */
type ContractedItems<
  Declared,
  Items extends readonly unknown[],
  Contract extends UsageContractId,
  Property extends PropertyKey,
  Kind extends "items" | "collection",
> = Kind extends "items"
  ? unknown extends Declared ? ContractItemCount<Contract, Items> : ContractItems<Contract, Items>
  : ContractCollectionItems<Contract, Extract<Property, string>, Items>;
type ApplyCollectionContract<
  Props,
  Property extends PropertyKey,
  Items extends readonly unknown[],
  Contract extends UsageContractId,
  Kind extends "items" | "collection",
> = Omit<Props, Property> &
  WithPropertyOptionality<
    Props,
    Property,
    Items & ContractedItems<CollectionItem<Props, Property>, Items, Contract, Property, Kind>
  >;
/** The collection property keeps the optionality its component declared. */
type WithPropertyOptionality<Props, Property extends PropertyKey, Value> =
  Record<never, never> extends Pick<Props, Property & keyof Props>
    ? { [Key in Property]?: Value }
    : { [Key in Property]: Value };

type RebindUnknownFirstArg<Value, Item> = NonNullable<Value> extends (
  ...args: infer Args
) => infer Result
  ? Args extends [infer First, ...infer Rest]
    ? First extends readonly unknown[]
      ? unknown extends First[number]
        ? (...args: [Item[], ...Rest]) => Result
        : Value
      : unknown extends First
        ? (...args: [Item, ...Rest]) => Result
        : Value
    : Value
  : Value;
type RebindCollectionEntry<Entry, Item> = Entry extends object
  ? { [Key in keyof Entry]: RebindUnknownFirstArg<Entry[Key], Item> }
  : Entry;
type RebindCollectionValue<Value, Item> = Value extends readonly (infer Entry)[]
  ? Value extends (infer _MutableEntry)[]
    ? RebindCollectionEntry<Entry, Item>[]
    : readonly RebindCollectionEntry<Entry, Item>[]
  : RebindUnknownFirstArg<Value, Item>;
/** Generic component wrappers can erase a collection item to unknown. For a
 * contract's identity collection, bind callbacks across related collection
 * rows to the inferred item while keeping each declared array shape. */
type RebindUnknownItemCallbacks<
  Props,
  Property extends PropertyKey,
  Items extends readonly unknown[],
  Enabled extends boolean,
> = Enabled extends true
  ? { [Key in keyof Props]: Key extends Property ? Props[Key] : RebindCollectionValue<Props[Key], Items[number]> }
  : Props;

/** Adds a version's JSON collection contract to its public component props. */
export type ContractedComponent<
  Component extends ElementType,
  Contract extends UsageContractId,
  Property extends PropertyKey,
  Kind extends "items" | "collection" = "items",
  RebindCallbacks extends boolean = Kind extends "items" ? true : false,
> = Component extends (...args: never[]) => infer Result
  ? <const Items extends readonly CollectionItem<PropsOf<Component>, Property>[]>(
      props: RebindUnknownItemCallbacks<
        ApplyCollectionContract<PropsOf<Component>, Property, Items, Contract, Kind>,
        Property,
        Items,
        RebindCallbacks
      >,
    ) => Result
  : Component;
