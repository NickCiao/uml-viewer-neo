use crate::cart::{basket::Basket, rules};
use crate::pricing::Priced as P;

pub struct Till { taken: u32 }

impl Till {
    pub fn new() -> Self { Till { taken: 0 } }

    pub fn total(&self) -> u32 { self.taken }

    pub fn ring(&mut self, basket: &Basket) -> String {
        let out = json::to_string(&basket.price()).unwrap_or_default();
        while self.taken < rules::max() as u32 { self.taken += 1; }
        loop { break; }
        let f = || 1;
        let g = move |x: &&str| x.len() > f();
        if let Some(Till { taken }) = Some(self) { let _ = taken; } else { let _ = g; }
        out
    }
}

#[tauri::command]
fn pay(amount: u32) -> bool { amount > 0 }

#[cfg(test)]
fn helper() {}
