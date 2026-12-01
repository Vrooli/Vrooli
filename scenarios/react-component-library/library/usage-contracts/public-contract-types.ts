import type { ComponentPropsWithRef, ElementType } from "react";
import type { ContractItemCount, ContractItems, UsageContractId } from "./generated-contract-limits";

type PropsOf<Component extends ElementType> = ComponentPropsWithRef<Component>;
/**
 * The element type the component declares for its collection property. It is
 * not narrowed to objects: a string collection keeps `string`, and a generic
 * component (whose parameter was erased to `unknown`) keeps `unknown`, so the
 * facade neither rejects every item nor invents a shape. Field requirements
 * apply only to object items (see generated-contract-limits.ts).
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
> = unknown extends Declared ? ContractItemCount<Contract, Items> : ContractItems<Contract, Items>;
type ApplyCollectionContract<
  Props,
  Property extends PropertyKey,
  Items extends readonly unknown[],
  Contract extends UsageContractId,
> = Omit<Props, Property> &
  WithPropertyOptionality<
    Props,
    Property,
    Items & ContractedItems<CollectionItem<Props, Property>, Items, Contract>
  >;
/** The collection property keeps the optionality its component declared. */
type WithPropertyOptionality<Props, Property extends PropertyKey, Value> =
  Record<never, never> extends Pick<Props, Property & keyof Props>
    ? { [Key in Property]?: Value }
    : { [Key in Property]: Value };

/** Adds a version's JSON collection contract to its public component props. */
export type ContractedComponent<
  Component extends ElementType,
  Contract extends UsageContractId,
  Property extends PropertyKey,
> = Component extends (...args: never[]) => infer Result
  ? <const Items extends readonly CollectionItem<PropsOf<Component>, Property>[]>(
      props: ApplyCollectionContract<PropsOf<Component>, Property, Items, Contract>,
    ) => Result
  : Component;
