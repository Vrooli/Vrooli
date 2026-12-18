import Mathlib.Combinatorics.SimpleGraph.Acyclic
import Mathlib.Tactic
import Mathlib.Combinatorics.SimpleGraph.Diam
import Mathlib.Data.Finset.Prod
import Mathlib.Algebra.Order.BigOperators.Group.Finset
import Mathlib.Algebra.Order.Field.Rat

namespace Graffiti268

open SimpleGraph

variable {V W : Type*}

/-- Contract the fibers of a vertex map, keeping edges between distinct fibers. -/
private def contractedGraph (G : SimpleGraph V) (f : V → W) : SimpleGraph W where
  Adj x y := x ≠ y ∧ ∃ u v, G.Adj u v ∧ f u = x ∧ f v = y
  symm := ⟨by
    rintro x y ⟨hxy, u, v, huv, hu, hv⟩
    exact ⟨hxy.symm, v, u, huv.symm, hv, hu⟩⟩
  loopless := ⟨fun _ h => h.1 rfl⟩

private theorem connected_contractedGraph {G : SimpleGraph V} (hG : G.Connected)
    {f : V → W} (hf : Function.Surjective f) : (contractedGraph G f).Connected := by
  rw [connected_iff]
  refine ⟨?_, Nonempty.map f hG.nonempty⟩
  intro x y
  obtain ⟨u, rfl⟩ := hf x
  obtain ⟨v, rfl⟩ := hf y
  obtain ⟨p⟩ := hG u v
  induction p with
  | nil => exact Reachable.rfl
  | @cons a b c hab _ ih =>
    by_cases e : f a = f b
    · exact e ▸ ih
    · exact (Adj.reachable (G := contractedGraph G f) ⟨e, a, b, hab, rfl, rfl⟩).trans ih

private theorem two_mul_card_components_le [Finite W] {H : SimpleGraph W}
    (hH : ∀ w, ∃ z, H.Adj w z) :
    2 * Nat.card H.ConnectedComponent ≤ Nat.card W := by
  classical
  choose root hr using fun c : H.ConnectedComponent => c.exists_rep
  choose neighbor hn using hH
  let pick : H.ConnectedComponent × Bool → W :=
    fun cb => if cb.2 then neighbor (root cb.1) else root cb.1
  have hp (c : H.ConnectedComponent) (b : Bool) : H.connectedComponentMk (pick (c, b)) = c := by
    cases b with
    | false => exact hr c
    | true => exact (ConnectedComponent.sound (hn (root c)).reachable.symm).trans (hr c)
  have hi : Function.Injective pick := by
    rintro ⟨c, b⟩ ⟨d, e⟩ he
    have hcd : c = d := (hp c b).symm.trans ((congrArg H.connectedComponentMk he).trans (hp d e))
    subst d
    cases b <;> cases e
    · rfl
    · exact ((hn (root c)).ne he).elim
    · exact ((hn (root c)).ne he.symm).elim
    · rfl
  simpa [Nat.card_prod, Nat.mul_comm] using Nat.card_le_card_of_injective _ hi

/-- A total dominating set in a connected graph is contained in a connected induced
subgraph on at most twice its cardinality minus two vertices. -/
theorem exists_small_connected_core [Fintype V] (G : SimpleGraph V) (hG : G.Connected)
    (D : Finset V) (hD : ∀ v, ∃ u ∈ D, G.Adj v u) :
    ∃ S : Finset V, D ⊆ S ∧ (G.induce (↑S : Set V)).Connected ∧ S.card + 2 ≤ 2 * D.card := by
  classical
  let H := G.induce (↑D : Set V)
  let C := H.ConnectedComponent
  choose neighbor hmem hadj using hD
  let anchor (v : V) : (↑D : Set V) :=
    if h : v ∈ D then ⟨v, h⟩ else ⟨neighbor v, hmem v⟩
  have anchor_in (v : (↑D : Set V)) : anchor v = v := by
    simp [anchor]
  have anchor_adj (v : V) (hv : v ∉ D) : G.Adj v (anchor v).val := by
    simpa [anchor, hv] using hadj v
  let component (v : V) : C := H.connectedComponentMk (anchor v)
  choose root hroot using fun c : C => c.exists_rep
  have root_component (c : C) : component (root c) = c := by
    change H.connectedComponentMk (anchor (root c)) = c
    rw [anchor_in]
    exact hroot c
  let Q := contractedGraph G component
  have hQ : Q.Connected := connected_contractedGraph hG (fun c => ⟨root c, root_component c⟩)
  obtain ⟨T, hTQ, hT⟩ := hQ.exists_isTree_le
  have exists_bridge (e : T.edgeSet) :
      ∃ p : V × V, G.Adj p.1 p.2 ∧ s(component p.1, component p.2) = e.val := by
    rcases e with ⟨e, he⟩
    revert he
    refine e.inductionOn ?_
    intro a b hab
    obtain ⟨_, u, v, huv, hu, hv⟩ := hTQ (show T.Adj a b from hab)
    exact ⟨(u, v), huv, by simp [hu, hv]⟩
  choose bridge hbridge using exists_bridge
  let : Fintype T.edgeSet := Fintype.ofFinite _
  let left := (Finset.univ : Finset T.edgeSet).image (fun e => (bridge e).1)
  let right := (Finset.univ : Finset T.edgeSet).image (fun e => (bridge e).2)
  let S := D ∪ left ∪ right
  have hDS : D ⊆ S := fun v hv => Finset.mem_union_left _ (Finset.mem_union_left _ hv)
  refine ⟨S, hDS, ?_, ?_⟩
  · let K := G.induce (↑S : Set V)
    let lift : (↑D : Set V) → (↑S : Set V) := fun v => ⟨v, hDS v.property⟩
    let rep (c : C) : (↑S : Set V) := lift (root c)
    have reach_rep (v : (↑S : Set V)) : K.Reachable v (rep (component v)) := by
      have ha : K.Reachable v (lift (anchor v)) := by
        by_cases hv : v.val ∈ D
        · have he : v = lift (anchor v) := Subtype.ext (by simp [lift, anchor, hv])
          exact he ▸ Reachable.rfl
        · exact (Adj.reachable (G := K) (anchor_adj v hv))
      have hr : H.Reachable (anchor v) (root (component v)) :=
        ConnectedComponent.exact (hroot (component v)).symm
      exact ha.trans (hr.map (G.induceHomOfLE hDS).toHom)
    have reach_edge {a b : C} (hab : T.Adj a b) : K.Reachable (rep a) (rep b) := by
      let e : T.edgeSet := ⟨s(a, b), hab⟩
      let u : (↑S : Set V) := ⟨(bridge e).1,
        Finset.mem_union_left _ (Finset.mem_union_right _ (Finset.mem_image.mpr ⟨e, Finset.mem_univ _, rfl⟩))⟩
      let v : (↑S : Set V) := ⟨(bridge e).2,
        Finset.mem_union_right _ (Finset.mem_image.mpr ⟨e, Finset.mem_univ _, rfl⟩)⟩
      have huv : K.Adj u v := (hbridge e).1
      have hp : s(component u, component v) = s(a, b) := (hbridge e).2
      have hr := (reach_rep u).symm.trans (huv.reachable.trans (reach_rep v))
      rcases Sym2.eq_iff.mp hp with ⟨hu, hv⟩ | ⟨hu, hv⟩
      · simpa only [hu, hv] using hr
      · simpa only [hu, hv] using hr.symm
    have reach_components (a b : C) : K.Reachable (rep a) (rep b) := by
      obtain ⟨p⟩ := hT.connected a b
      induction p with
      | nil => exact Reachable.rfl
      | cons hab _ ih => exact (reach_edge hab).trans ih
    rw [connected_iff]
    refine ⟨fun u v => (reach_rep u).trans ((reach_components _ _).trans (reach_rep v).symm), ?_⟩
    obtain ⟨v⟩ := hG.nonempty
    exact ⟨lift (anchor v)⟩
  · have hH (v : (↑D : Set V)) : ∃ u, H.Adj v u :=
      ⟨⟨neighbor v, hmem v⟩, hadj v⟩
    have hc : 2 * Nat.card C ≤ D.card := by
      simpa using two_mul_card_components_le hH
    have ht : Nat.card T.edgeSet + 1 = Nat.card C :=
      (isTree_iff_connected_and_card.mp hT).2
    have hleft : left.card ≤ Nat.card T.edgeSet := by
      simpa [left, Nat.card_eq_fintype_card] using
        (Finset.card_image_le (s := (Finset.univ : Finset T.edgeSet))
          (f := fun e => (bridge e).1))
    have hright : right.card ≤ Nat.card T.edgeSet := by
      simpa [right, Nat.card_eq_fintype_card] using
        (Finset.card_image_le (s := (Finset.univ : Finset T.edgeSet))
          (f := fun e => (bridge e).2))
    have hS : S.card ≤ D.card + left.card + right.card :=
      (Finset.card_union_le _ _).trans (Nat.add_le_add_right (Finset.card_union_le _ _) _)
    omega

end Graffiti268

namespace Graffiti268

open SimpleGraph
open scoped BigOperators

variable {V : Type*}

/-- Distinct ordered pairs of central vertices. Each unordered pair occurs in both
orders, which give the same distance. -/
noncomputable def centerPairs [Fintype V] (G : SimpleGraph V) : Finset (V × V) := by
  classical
  exact (Finset.univ.filter (· ∈ G.center)).offDiag

@[simp] theorem mem_centerPairs [Fintype V] {G : SimpleGraph V} {p : V × V} :
    p ∈ centerPairs G ↔ p.1 ∈ G.center ∧ p.2 ∈ G.center ∧ p.1 ≠ p.2 := by
  classical
  simp [centerPairs, Finset.mem_offDiag]

/-- The mean distance between distinct central vertices, with value zero if there is
no such pair. -/
noncomputable def meanCenterDistance [Fintype V] (G : SimpleGraph V) : ℚ :=
  (∑ p ∈ centerPairs G, (G.dist p.1 p.2 : ℚ)) / (centerPairs G).card

theorem meanCenterDistance_lt_of_exists [Fintype V] {G : SimpleGraph V} {k : ℕ}
    (hle : ∀ a ∈ G.center, ∀ b ∈ G.center, a ≠ b → G.dist a b ≤ k)
    (hlt : ∃ a ∈ G.center, ∃ b ∈ G.center, a ≠ b ∧ G.dist a b < k) :
    meanCenterDistance G < k := by
  obtain ⟨a, ha, b, hb, hab, hd⟩ := hlt
  have hp : (a, b) ∈ centerPairs G := mem_centerPairs.mpr ⟨ha, hb, hab⟩
  have hcard : (0 : ℚ) < (centerPairs G).card := by
    exact_mod_cast Finset.card_pos.mpr ⟨(a, b), hp⟩
  rw [meanCenterDistance, div_lt_iff₀ hcard, mul_comm]
  calc
    (∑ p ∈ centerPairs G, (G.dist p.1 p.2 : ℚ)) <
        ∑ _p ∈ centerPairs G, (k : ℚ) := by
          refine Finset.sum_lt_sum (fun p hmem ↦ ?_) ⟨(a, b), hp, ?_⟩
          · obtain ⟨hp₁, hp₂, hneq⟩ := mem_centerPairs.mp hmem
            exact_mod_cast hle p.1 hp₁ p.2 hp₂ hneq
          · exact_mod_cast hd
    _ = (centerPairs G).card * (k : ℚ) := by simp

theorem meanCenterDistance_lt_of_forall [Fintype V] {G : SimpleGraph V} {k : ℕ}
    (hk : 0 < k)
    (hlt : ∀ a ∈ G.center, ∀ b ∈ G.center, a ≠ b → G.dist a b < k) :
    meanCenterDistance G < k := by
  classical
  by_cases h : (centerPairs G).Nonempty
  · obtain ⟨p, hp⟩ := h
    obtain ⟨hp₁, hp₂, hneq⟩ := mem_centerPairs.mp hp
    exact meanCenterDistance_lt_of_exists
      (fun a ha b hb hab ↦ (hlt a ha b hb hab).le)
      ⟨p.1, hp₁, p.2, hp₂, hneq, hlt p.1 hp₁ p.2 hp₂ hneq⟩
  · have hempty : centerPairs G = ∅ := Finset.not_nonempty_iff_eq_empty.mp h
    simpa [meanCenterDistance, hempty] using (show (0 : ℚ) < k by exact_mod_cast hk)

private theorem dist_le_length_of_mem_support {G : SimpleGraph V} {x y z : V}
    {p : G.Walk x y} (hz : z ∈ p.support) : G.dist x z ≤ p.length := by
  obtain ⟨q, r, rfl⟩ := p.mem_support_iff_exists_append.mp hz
  exact (dist_le q).trans (by simp)

/-- Every walk between opposite sides of a bridge crosses that bridge. Its two
segments give a lower bound on the distance between the two vertices. -/
private theorem dist_add_one_add_dist_le_of_isBridge
    {G : SimpleGraph V} (hG : G.Connected) {a b x y : V} (hab : G.Adj a b)
    (hbridge : G.IsBridge s(a, b))
    (hx : G.dist x a < G.dist x b) (hy : G.dist y b < G.dist y a) :
    G.dist x a + 1 + G.dist y b ≤ G.dist x y := by
  obtain ⟨p, hp⟩ := hG.exists_walk_length_eq_dist x a
  obtain ⟨q, hq⟩ := hG.exists_walk_length_eq_dist y b
  obtain ⟨r, hr⟩ := hG.exists_walk_length_eq_dist x y
  have hp' : s(a, b) ∉ p.edges := fun h ↦
    hx.not_ge ((dist_le_length_of_mem_support (p.snd_mem_support_of_mem_edges h)).trans_eq hp)
  have hq' : s(a, b) ∉ q.edges := fun h ↦
    hy.not_ge ((dist_le_length_of_mem_support (q.fst_mem_support_of_mem_edges h)).trans_eq hq)
  have he := isBridge_iff_forall_walk_mem_edges.mp hbridge ((p.reverse.append r).append q)
  have hr' : s(a, b) ∈ r.edges := by
    simpa [hp', hq'] using he
  rcases (Walk.isSubwalk_toWalk_iff_mem_edges hab).mpr hr' with h | h
  · obtain ⟨p', q', h⟩ := h
    have hlength : r.length = p'.length + 1 + q'.length := by simp [h]
    have hfirst := dist_le p'
    have hlast : G.dist y b ≤ q'.length := G.dist_comm.trans_le (dist_le q')
    omega
  · obtain ⟨p', q', h⟩ := h
    have hlength : r.length = p'.length + 1 + q'.length := by simp [h]
    have hfirst := dist_le p'
    have hlast : G.dist y a ≤ q'.length := G.dist_comm.trans_le (dist_le q')
    omega

/-- The two vertices at consecutive positions on a diametral tree path have
distance bounds determined by their positions on the path. -/
private theorem tree_edge_dist_le [Finite V] {T : SimpleGraph V} (hT : T.IsTree)
    {i : ℕ} (hi : i < T.diam) :
    ∃ a b, T.Adj a b ∧
      (∀ x, T.dist a x ≤ max i (T.diam - i)) ∧
      (∀ x, T.dist b x ≤ max (i + 1) (T.diam - (i + 1))) := by
  have := hT.connected.nonempty
  have hfinite : T.ediam ≠ ⊤ := connected_iff_ediam_ne_top.mp hT.connected
  obtain ⟨u, v, huv⟩ := T.exists_dist_eq_diam
  obtain ⟨p, hp⟩ := hT.connected.exists_walk_length_eq_dist u v
  let a := p.getVert i
  let b := p.getVert (i + 1)
  have hab : T.Adj a b := p.adj_getVert_succ (by omega)
  have hbridge : T.IsBridge s(a, b) := isAcyclic_iff_forall_adj_isBridge.mp hT.isAcyclic hab
  have hua : T.dist u a = i := by
    rw [← length_eq_dist_of_subwalk hp (p.isSubwalk_take i), p.take_length, min_eq_left]
    omega
  have hub : T.dist u b = i + 1 := by
    rw [← length_eq_dist_of_subwalk hp (p.isSubwalk_take (i + 1)), p.take_length, min_eq_left]
    omega
  have hva : T.dist v a = T.diam - i := by
    rw [T.dist_comm, ← length_eq_dist_of_subwalk hp (p.isSubwalk_drop i), p.drop_length, hp, huv]
  have hvb : T.dist v b = T.diam - (i + 1) := by
    rw [T.dist_comm, ← length_eq_dist_of_subwalk hp (p.isSubwalk_drop (i + 1)), p.drop_length, hp, huv]
  have hbds (x : V) :
      T.dist x a ≤ max i (T.diam - i) ∧ T.dist x b ≤ max (i + 1) (T.diam - (i + 1)) := by
    rcases hT.dist_eq_dist_add_one_of_adj x hab with hxa | hxb
    · have h := dist_add_one_add_dist_le_of_isBridge hT.connected hab hbridge
        (x := u) (y := x) (by omega) (by omega)
      have hdiam : T.dist u x ≤ T.diam := dist_le_diam hfinite
      exact ⟨(show T.dist x a ≤ T.diam - i by omega).trans (le_max_right _ _),
        (show T.dist x b ≤ T.diam - (i + 1) by omega).trans (le_max_right _ _)⟩
    · have h := dist_add_one_add_dist_le_of_isBridge hT.connected hab hbridge
        (x := x) (y := v) (by omega) (by omega)
      have hdiam : T.dist x v ≤ T.diam := dist_le_diam hfinite
      exact ⟨(show T.dist x a ≤ i by omega).trans (le_max_left _ _),
        (show T.dist x b ≤ i + 1 by omega).trans (le_max_left _ _)⟩
  exact ⟨a, b, hab, fun x ↦ T.dist_comm.trans_le (hbds x).1,
    fun x ↦ T.dist_comm.trans_le (hbds x).2⟩

/-- A diametral path of a finite tree has a midpoint within half its diameter,
rounded up, of every vertex. -/
theorem tree_midpoint_dist_le [Finite V] {T : SimpleGraph V} (hT : T.IsTree) :
    ∃ a, ∀ x, T.dist a x ≤ (T.diam + 1) / 2 := by
  have := hT.connected.nonempty
  by_cases hdiam : T.diam = 0
  · refine ⟨Classical.ofNonempty, fun x ↦ ?_⟩
    have hfinite : T.ediam ≠ ⊤ := connected_iff_ediam_ne_top.mp hT.connected
    simpa [hdiam] using (T.dist_le_diam hfinite (v := x))
  · obtain ⟨a, _, _, ha, _⟩ := tree_edge_dist_le hT (i := T.diam / 2) (by omega)
    refine ⟨a, fun x ↦ (ha x).trans ?_⟩
    rw [max_le_iff]
    omega

/-- Both middle vertices of an odd diametral path satisfy the midpoint bound. -/
theorem tree_adjacent_midpoints_dist_le [Finite V] {T : SimpleGraph V} (hT : T.IsTree)
    (hodd : T.diam % 2 = 1) :
    ∃ a b, T.Adj a b ∧ (∀ x, T.dist a x ≤ (T.diam + 1) / 2) ∧
      (∀ x, T.dist b x ≤ (T.diam + 1) / 2) := by
  obtain ⟨a, b, hab, ha, hb⟩ := tree_edge_dist_le hT (i := T.diam / 2) (by omega)
  refine ⟨a, b, hab, fun x ↦ (ha x).trans ?_, fun x ↦ (hb x).trans ?_⟩ <;> rw [max_le_iff] <;> omega

end Graffiti268

namespace Graffiti268
open SimpleGraph
variable {V : Type*}

def TotalDominates (G : SimpleGraph V) (D : Finset V) : Prop :=
  ∀ v, ∃ u ∈ D, G.Adj v u

theorem exists_totalDominationCard [Fintype V] [Nontrivial V] {G : SimpleGraph V}
    (hG : G.Connected) : ∃ k : ℕ, ∃ D : Finset V, D.card = k ∧ TotalDominates G D := by
  refine ⟨Fintype.card V, Finset.univ, Finset.card_univ, ?_⟩
  intro v
  obtain ⟨u, hadj⟩ := hG.preconnected.exists_adj_of_nontrivial v
  exact ⟨u, Finset.mem_univ _, hadj⟩

noncomputable def totalDominationNumber [Fintype V] [Nontrivial V] {G : SimpleGraph V}
    (hG : G.Connected) : ℕ := by
  classical
  exact Nat.find (exists_totalDominationCard hG)

theorem totalDominationNumber_spec [Fintype V] [Nontrivial V] {G : SimpleGraph V}
    (hG : G.Connected) :
    ∃ D : Finset V, D.card = totalDominationNumber hG ∧ TotalDominates G D := by
  classical
  exact Nat.find_spec (exists_totalDominationCard hG)

theorem two_le_card_of_totalDominates [Nonempty V] {G : SimpleGraph V} {D : Finset V}
    (hD : TotalDominates G D) : 2 ≤ D.card := by
  obtain ⟨u, hu, _⟩ := hD Classical.ofNonempty
  obtain ⟨v, hv, hadj⟩ := hD u
  exact Finset.one_lt_card.mpr ⟨u, hu, v, hv, hadj.ne⟩

/-- A geodesic in a finite graph visits each vertex at most once. -/
theorem diam_lt_card [Fintype V] {T : SimpleGraph V} (hT : T.Connected) :
    T.diam < Fintype.card V := by
  let _ : Nonempty V := hT.nonempty
  obtain ⟨u, v, huv⟩ := T.exists_dist_eq_diam
  obtain ⟨p, hpath, hlen⟩ := hT.exists_path_of_dist u v
  rw [← huv, ← hlen]
  exact hpath.length_lt

/-- A distance bound within a tree in the core transfers to all vertices using one extra edge. -/
theorem eccent_le_of_core_dist {G : SimpleGraph V} {D S : Finset V}
    (hG : G.Connected) (hD : TotalDominates G D) (hDS : D ⊆ S)
    {T : SimpleGraph (↑S : Set V)} (hsub : T ≤ G.induce (↑S : Set V))
    (hT : T.Connected) {a : (↑S : Set V)} {k : ℕ}
    (ha : ∀ x, T.dist a x ≤ k) : G.eccent (a : V) ≤ ((k + 1 : ℕ) : ℕ∞) := by
  rw [G.eccent_le_iff]
  intro v
  obtain ⟨u, hu, huv⟩ := hD v
  let u' : (↑S : Set V) := ⟨u, hDS hu⟩
  let φ : T →g G :=
    ⟨Subtype.val, fun hadj => (SimpleGraph.induce_adj (G := G)).mp (hsub hadj)⟩
  obtain ⟨p, hlen⟩ := hT.exists_walk_length_eq_dist a u'
  have hwalk : G.dist (a : V) u ≤ k := by
    calc
      G.dist (a : V) u ≤ (p.map φ).length := G.dist_le (p.map φ)
      _ = T.dist a u' := by simpa using hlen
      _ ≤ k := ha u'
  have hv : G.dist u v = 1 := G.dist_eq_one_iff_adj.mpr huv.symm
  have hav : G.dist (a : V) v ≤ k + 1 := by
    exact (hG.dist_triangle (u := (a : V)) (v := u) (w := v)).trans
      (hv ▸ Nat.add_le_add_right hwalk 1)
  rw [← (hG.preconnected (a : V) v).coe_dist_eq_edist]
  exact_mod_cast hav

end Graffiti268

/-- Written on the Wall II, Conjecture 268. The source average is zero
    at a singleton center and otherwise uses distinct center pairs. -/
def MathResearchTarget.Goal.{u} : Prop :=
  ∀ (V : Type u) [Fintype V] [Nontrivial V] (G : SimpleGraph V) (hG : G.Connected),
    ⌊1 + Graffiti268.meanCenterDistance G⌋₊ ≤ Graffiti268.totalDominationNumber hG
