"""folio: mutual fund and SIP returns, the way Indian investors measure them."""

from .returns import ReturnsError, absolute_return, cagr, xirr, xnpv
from .sip import lumpsum, monthly_for_goal, sip, sip_closed_form

__all__ = ["ReturnsError", "absolute_return", "cagr", "lumpsum", "monthly_for_goal", "sip", "sip_closed_form", "xirr", "xnpv"]
__version__ = "1.0.0"
