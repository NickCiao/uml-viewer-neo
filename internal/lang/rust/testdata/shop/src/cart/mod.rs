pub mod basket;

pub(self) fn limit() -> usize { 20 }

pub mod rules {
    pub fn max() -> usize { super::limit() }

    mod hidden {
        pub fn secret() -> bool { true && !false || false }
    }
}
