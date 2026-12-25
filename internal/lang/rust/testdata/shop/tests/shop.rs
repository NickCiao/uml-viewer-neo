// The tests cargo-mutants ran to write ../../outcomes.json, beside the two
// the sample has. The sample is here to be read, and is not built as it is:
// to run them it was given serde's derive feature and a stand-in for
// tauri's command attribute.
use shop::money::Money;
use shop::{open, Basket};

#[test]
fn a_basket_is_rung_up() {
    let mut basket = Basket::default();
    basket.add(Money(250), 2).unwrap();
    basket.add(Money(250), 1).unwrap();
    let mut till = open();
    assert_eq!(till.ring(&basket), "750");
    assert_eq!(till.total(), 20);
}

#[test]
fn money_is_shown_in_units_and_cents() {
    assert_eq!(Money(1205).to_string(), "12.05");
}
