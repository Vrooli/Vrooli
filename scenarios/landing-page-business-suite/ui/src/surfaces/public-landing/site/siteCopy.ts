/** Neutral site vocabulary. Business facts come from Branding, never from here. */
export const siteCopy = {
  skip: 'Skip to content', menu: 'Menu', primaryNavLabel: 'Site', footerLabel: 'Site footer',
  home: 'Home', download: 'Download', contact: 'Contact', privacy: 'Privacy', terms: 'Terms', signIn: 'Sign in', account: 'Account',
  sendMessage: 'Send us a message',

  contactPage: {
    title: 'Contact',
    heading: 'How can we help?',
    lede: 'Ask a question, report a bug or request a refund. Please leave out passwords and card details.',
    description: 'Get in touch for support, refunds, bug reports, or feature requests.',
    formHeading: 'Send a message',
    emailHeading: 'Email', addressHeading: 'Mailing address', refundHeading: 'Refunds',
    refundBody: 'Check refund eligibility in the terms',
    topicLegend: 'What is this about?',
    email: 'Your email', emailHint: 'We only use this to reply.',
    orderId: 'Order or subscription ID', optional: 'optional', orderHint: 'Found in your Stripe receipt email.',
    subject: 'Subject', message: 'Message',
    submit: 'Send message', submitting: 'Sending…',
    errors: {
      emailRequired: 'Enter your email address.',
      emailInvalid: 'Enter an email address like name@example.com.',
      subjectRequired: 'Add a short subject.',
      subjectLong: 'Keep the subject under 200 characters.',
      messageRequired: 'Tell us a little more.',
      messageShort: 'Add a few more details so we can help (at least 10 characters).',
      unconfirmed: 'We could not confirm receipt. Your message is still here.',
      timeout: 'That took too long. Check your connection and try again.',
      network: 'We could not reach the server. Check your connection and try again.',
      server: 'Something went wrong on our side. Your message was not sent — please try again.',
    },
  },
  topics: {
    general: { label: 'General question', description: 'Anything else on your mind' },
    bug: { label: 'Report a bug', description: 'Something is not working' },
    feature: { label: 'Suggest a feature', description: 'An idea that would help you' },
    refund: { label: 'Request a refund', description: 'Tell us which payment to review' },
  },

  thankYou: {
    title: 'Thank you', description: 'Thank you for getting in touch.',
    message: { heading: 'Message received.', body: 'Keep your reference number for follow-up.' },
    refund: { heading: 'Refund request received.', body: 'Your request is pending review. It does not cancel a subscription.' },
    household: { heading: 'Collect your household license', body: 'Sign in with your checkout email. Once the purchase appears, choose Save license. Return to the app and choose that file on each computer at home.' },
    checkout: { heading: 'Connect your payment.', body: 'Sign in with the email you paid with. Your account and your apps then show what you bought.' },
    waitlist: { heading: 'You are on the list.', body: 'We will email you once — when it is ready.' },
    credits: { heading: 'Check your credit balance.', body: 'Open the account you used at checkout. If a charge appears without the credits, contact support before paying again.' },
    creditsFromApp: { heading: 'Check your balance in the app.', body: 'You can close this tab and go back to the app. If your balance hasn’t changed, check your receipt before trying again.' },
    home: 'Back to home', contact: 'Contact us', account: 'View your account',
    questions: 'Questions?',
  },

  legal: {
    privacy: { title: 'Privacy Policy', description: 'How we collect, use, and protect your information.' },
    terms: { title: 'Terms and Conditions', description: 'The terms that govern use of our website, apps, and subscriptions.' },
    effective: 'Effective', contents: 'On this page', questions: 'Questions about this document?', contact: 'Contact us',
  },

  notFound: {
    title: 'Page not found', description: 'The page you were looking for does not exist.',
    heading: 'Page not found',
    body: 'The link may be broken, or the page may have moved.',
    home: 'Go to home', contact: 'Contact us',
  },
  unavailable: {
    title: 'Temporarily unavailable', heading: 'This page is currently unavailable.',
    body: 'This page could not be loaded just now. Please try again in a moment.', retry: 'Try again', contact: 'Contact us',
  },
  loading: 'Loading page…',
} as const;
