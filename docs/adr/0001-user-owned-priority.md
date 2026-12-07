# User-owned priority

Status: superseded by ADR-0003.

A lead is promoted or demoted automatically only while it is in the New stage
and the user has not made a manual priority or stage decision. Promoting,
demoting, or moving a lead out of New sets a priority lock that later ratings
cannot override. The alternative, letting every rating decide board membership,
made the board unpredictable and could remove a lead the user was actively
pursuing. The lock keeps the rating advisory and the user in control.
