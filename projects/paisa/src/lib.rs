//! Exact money arithmetic for Indian rupees.
//!
//! ```
//! use paisa::{Money, Rounding, allocate, gst, words, format, Grouping};
//!
//! let bill = Money::parse("₹1,000").unwrap();
//! let shares = paisa::split_even(bill, 3).unwrap();
//! assert_eq!(shares.iter().map(|s| s.to_string()).collect::<Vec<_>>(), ["333.34", "333.33", "333.33"]);
//!
//! let line = gst::exclusive(Money::parse("999").unwrap(), "18", gst::Supply::IntraState).unwrap();
//! assert_eq!((line.cgst.to_string(), line.total.to_string()), ("89.91".into(), "1178.82".into()));
//!
//! assert_eq!(format::format(Money::from_paise(1234567890), Grouping::Indian, true), "₹1,23,45,678.90");
//! assert_eq!(words::amount(Money::parse("100001").unwrap(), Grouping::Indian), "Rupees One Lakh One Only");
//! # let _ = (Rounding::HalfEven, allocate);
//! ```

// Numbers like 1_00_000 (one lakh) are grouped the Indian way on purpose.
#![allow(clippy::inconsistent_digit_grouping)]

pub mod format;
pub mod gst;
pub mod money;
pub mod round;
pub mod split;
pub mod words;

pub use format::Grouping;
pub use money::{Error, Money};
pub use round::{Rounding, div_round};
pub use split::{allocate, split_even};
