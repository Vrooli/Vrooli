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

/** Match the component's declared row, including an object whose generic
 * payload was erased to unknown. Exact shape matching avoids narrowing a
 * callback that receives some other object sharing only a subset of fields. */
type DeclaresItem<Parameter, Declared> = [Parameter] extends [Declared]
  ? [Declared] extends [Parameter] ? true : false
  : false;

type RebindItemFirstArg<Value, Declared, Item> = NonNullable<Value> extends (
  ...args: infer Args
) => infer Result
  ? Args extends [infer First, ...infer Rest]
    ? First extends readonly (infer Element)[]
      ? DeclaresItem<Element, Declared> extends true
        ? (...args: [First extends unknown[] ? Item[] : readonly Item[], ...Rest]) => Result
        : Value
      : DeclaresItem<First, Declared> extends true
        ? (...args: [Item, ...Rest]) => Result
        : Value
    : Value
  : Value;
type RebindCollectionEntry<Entry, Declared, Item> = Entry extends object
  ? { [Key in keyof Entry]: RebindItemFirstArg<Entry[Key], Declared, Item> }
  : Entry;
type RebindCollectionValue<Value, Declared, Item> = Value extends readonly (infer Entry)[]
  ? Value extends unknown[]
    ? RebindCollectionEntry<Entry, Declared, Item>[]
    : readonly RebindCollectionEntry<Entry, Declared, Item>[]
  : Value extends { selectable?: unknown }
    ? RebindCollectionEntry<Value, Declared, Item>
    : RebindItemFirstArg<Value, Declared, Item>;
/** Bind callbacks for the contract's identity collection to the inferred row. */
type RebindItemCallbacks<
  Props,
  Property extends PropertyKey,
  Declared,
  Items extends readonly unknown[],
  Enabled extends boolean,
> = Enabled extends true
  ? { [Key in keyof Props]: Key extends Property ? Props[Key] : RebindCollectionValue<Props[Key], Declared, Items[number]> }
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
      props: RebindItemCallbacks<
        ApplyCollectionContract<PropsOf<Component>, Property, Items, Contract, Kind>,
        Property,
        CollectionItem<PropsOf<Component>, Property>,
        Items,
        RebindCallbacks
      >,
    ) => Result
  : Component;
