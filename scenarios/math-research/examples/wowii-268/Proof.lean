by
  intro V _ _ G hG
  classical
  obtain ⟨D, hcard, hD⟩ := Graffiti268.totalDominationNumber_spec hG
  rw [← hcard]
  have hg := Graffiti268.two_le_card_of_totalDominates hD
  obtain ⟨S, hDS, hS, hsize⟩ := Graffiti268.exists_small_connected_core G hG D hD
  obtain ⟨T, hsub, hT⟩ := hS.exists_isTree_le
  have hdiam := Graffiti268.diam_lt_card hT.connected
  change T.diam < Fintype.card (↥S) at hdiam
  rw [Fintype.card_coe] at hdiam
  let k := (T.diam + 1) / 2
  have hk : k + 1 ≤ D.card := by dsimp [k]; omega
  obtain ⟨a, ha⟩ := Graffiti268.tree_midpoint_dist_le hT
  have hrad : G.radius ≤ ((k + 1 : ℕ) : ℕ∞) :=
    SimpleGraph.radius_le_eccent.trans
      (Graffiti268.eccent_le_of_core_dist hG hD hDS hsub hT.connected ha)
  have hradG : G.radius ≤ (D.card : ℕ∞) := hrad.trans (by exact_mod_cast hk)
  have hdist (u : V) (hu : u ∈ G.center) (v : V) : G.edist u v ≤ G.radius :=
    SimpleGraph.edist_le_eccent.trans (SimpleGraph.mem_center_iff u |>.mp hu).le
  have hmean : Graffiti268.meanCenterDistance G < D.card := by
    by_cases hr : G.radius < (D.card : ℕ∞)
    · apply Graffiti268.meanCenterDistance_lt_of_forall (by omega)
      intro u hu v _ _
      have h := (hdist u hu v).trans_lt hr
      rw [← (hG.preconnected u v).coe_dist_eq_edist] at h
      exact_mod_cast h
    have hre : G.radius = (D.card : ℕ∞) := le_antisymm hradG (le_of_not_gt hr)
    have heq : k + 1 = D.card := by
      rw [hre] at hrad
      exact le_antisymm hk (by exact_mod_cast hrad)
    have hodd : T.diam % 2 = 1 := by dsimp [k] at heq; omega
    obtain ⟨b, c, hbc, hb, hc⟩ := Graffiti268.tree_adjacent_midpoints_dist_le hT hodd
    have center_of_midpoint (x : (↑S : Set V)) (hx : ∀ y, T.dist x y ≤ k) :
        (x : V) ∈ G.center := by
      rw [SimpleGraph.mem_center_iff]
      refine le_antisymm ?_ SimpleGraph.radius_le_eccent
      rw [hre, ← heq]
      exact Graffiti268.eccent_le_of_core_dist hG hD hDS hsub hT.connected hx
    have hbcG : G.Adj (b : V) (c : V) := SimpleGraph.induce_adj.mp (hsub hbc)
    apply Graffiti268.meanCenterDistance_lt_of_exists
    · intro u hu v _ _
      have h := (hdist u hu v).trans hradG
      rw [← (hG.preconnected u v).coe_dist_eq_edist] at h
      exact_mod_cast h
    · refine ⟨b, center_of_midpoint b hb, c, center_of_midpoint c hc, hbcG.ne, ?_⟩
      rw [G.dist_eq_one_iff_adj.mpr hbcG]
      omega
  apply Nat.lt_succ_iff.mp
  apply (Nat.floor_lt' (Nat.succ_ne_zero D.card)).2
  push_cast
  linarith
