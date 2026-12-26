by
  intro n
  let p := (n.factorial + 1).minFac
  have hpos := Nat.factorial_pos n
  have hp : p.Prime := Nat.minFac_prime (by omega)
  refine ⟨p, ?_, hp⟩
  by_contra hn
  have hfac : p ∣ n.factorial := Nat.dvd_factorial hp.pos (by omega)
  have hsum : p ∣ n.factorial + 1 := Nat.minFac_dvd _
  have hone : p ∣ 1 := (Nat.dvd_add_right hfac).mp hsum
  exact hp.ne_one (Nat.dvd_one.mp hone)
